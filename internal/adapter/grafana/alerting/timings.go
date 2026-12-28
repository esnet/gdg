package alerting

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/esnet/gdg/internal/domain"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
)

// ListAlertTimings lists TimeInterval resources in the configured namespace via
// the App Platform (/apis) notifications.alerting.grafana.app API. If name is
// non-empty, only the interval with that exact metadata.name is returned.
func (a *serviceImpl) ListAlertTimings(name string) ([]*domain.TimeIntervalGdg, error) {
	client, _, apiVersion, err := a.timeIntervalClient()
	if err != nil {
		return nil, err
	}

	ctx := context.Background()
	list, err := client.List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to list time intervals via app platform api: %w", err)
	}

	results := make([]*domain.TimeIntervalGdg, 0, len(list.Items))
	for i := range list.Items {
		gdg := &domain.TimeIntervalGdg{
			Resource:      list.Items[i].Object,
			GdgApiVersion: apiVersion,
		}
		// Filter by the human-readable spec.name, not the base64 metadata.name.
		if name != "" && gdg.Name() != name {
			continue
		}
		results = append(results, gdg)
	}
	return results, nil
}

// DownloadAlertTimings saves matching time intervals to the configured storage
// location, one file per interval named after its metadata.name. If name is
// non-empty, only that interval is downloaded.
func (a *serviceImpl) DownloadAlertTimings(name string) ([]string, error) {
	intervals, err := a.ListAlertTimings(name)
	if err != nil {
		return nil, err
	}

	var files []string
	for _, interval := range intervals {
		// Use human-readable spec.name for the filename on disk.
		displayName := interval.Name()
		if displayName == "" {
			slog.Warn("skipping time interval without a spec.name")
			continue
		}

		packed, marshalErr := json.MarshalIndent(interval, "", "\t")
		if marshalErr != nil {
			return nil, fmt.Errorf("unable to serialize data to JSON. %w", marshalErr)
		}

		filePath := a.Resources.BuildResourcePath(a.GrafanaConf, displayName, domain.TimeIntervalResource, a.IsLocal(), false)
		if writeErr := a.Storage.WriteFile(filePath, packed); writeErr != nil {
			return nil, fmt.Errorf("unable to write file. %w", writeErr)
		}
		files = append(files, filePath)
	}
	return files, nil
}

// ClearAlertTimings deletes matching time intervals. If name is non-empty,
// only that interval is deleted.
func (a *serviceImpl) ClearAlertTimings(name string) ([]string, error) {
	client, _, _, err := a.timeIntervalClient()
	if err != nil {
		return nil, err
	}

	intervals, err := a.ListAlertTimings(name)
	if err != nil {
		return nil, err
	}

	ctx := context.Background()
	var cleared []string
	for _, interval := range intervals {
		displayName := interval.Name()
		metaName := interval.MetadataName()
		if metaName == "" {
			slog.Warn("skipping time interval without a metadata name")
			continue
		}

		if delErr := client.Delete(ctx, metaName, metav1.DeleteOptions{}); delErr != nil {
			slog.Error("unable to delete time interval", "name", displayName, "err", delErr)
			continue
		}
		cleared = append(cleared, displayName)
	}
	return cleared, nil
}

// UploadAlertTimings makes the server fully reflect local storage: it
// creates/updates every matching local interval, then removes any matching
// server-side interval that has no local file, since GDG is the source of
// truth. If name is non-empty, only that interval is reconciled.
//
// Each file's gdg_api_version is used to resolve the target API version via
// ResolveAPIVersion: if the manifest version is still served by the server,
// it is used exactly; otherwise the closest matching served version is chosen
// and a warning is logged.
func (a *serviceImpl) UploadAlertTimings(name string) ([]string, error) {
	intervalsPath := a.GrafanaConf.GetPath(domain.TimeIntervalResource, a.GrafanaConf.GetOrganizationName())
	filesInDir, err := a.Storage.FindAllFiles(intervalsPath, true)
	if err != nil {
		return nil, fmt.Errorf("unable to find any time intervals to upload from storage engine, err: %w", err)
	}

	ctx := context.Background()
	local := make(map[string]bool)
	var uploaded []string
	for _, file := range filesInDir {
		if !strings.HasSuffix(file, ".json") {
			slog.Debug("Only json files are supported, skipping", "filename", file)
			continue
		}
		rawEntity, readErr := a.Storage.ReadFile(file)
		if readErr != nil {
			slog.Warn("Unable to read file", "filename", file, "err", readErr)
			continue
		}

		var gdg domain.TimeIntervalGdg
		if umErr := json.Unmarshal(rawEntity, &gdg); umErr != nil {
			slog.Warn("Failed to unmarshal time interval resource", "filename", file, "err", umErr)
			continue
		}
		// Use human-readable spec.name for filtering and tracking; metadata.name
		// (base64 encoded by Grafana) is used only for K8s API calls.
		displayName := gdg.Name()
		if displayName == "" {
			slog.Warn("skipping time interval file without a spec.name", "filename", file)
			continue
		}
		if name != "" && displayName != name {
			continue
		}
		local[displayName] = true

		// Resolve the API version from the manifest, then build a per-file client.
		resolvedVersion := a.ResolveAPIVersion(domain.TimeIntervalDescriptor, gdg.GdgApiVersion)
		client, ns, apiVersion, clientErr := a.K8sResourceClientForVersion(domain.TimeIntervalDescriptor, resolvedVersion)
		if clientErr != nil {
			slog.Error("unable to build K8s client for time interval upload", "name", displayName, "file", file, "err", clientErr)
			continue
		}

		obj := &unstructured.Unstructured{Object: gdg.Resource}
		obj.SetNamespace(ns)
		obj.SetAPIVersion(apiVersion)
		obj.SetKind(domain.TimeIntervalKind)
		obj.SetResourceVersion("")

		metaName := gdg.MetadataName()
		if upErr := upsertTimeInterval(ctx, client, metaName, obj); upErr != nil {
			slog.Error("unable to upload time interval", "name", displayName, "file", file, "err", upErr)
			continue
		}
		uploaded = append(uploaded, displayName)
	}

	// Prune: remove server-side intervals with no local file. Use the preferred
	// server version for the prune client (no manifest to read from).
	pruneClient, _, _, err := a.timeIntervalClient()
	if err != nil {
		return uploaded, fmt.Errorf("unable to build client for time interval prune step: %w", err)
	}
	serverIntervals, err := a.ListAlertTimings(name)
	if err != nil {
		return uploaded, fmt.Errorf("unable to list time intervals to prune orphaned entries: %w", err)
	}
	for _, interval := range serverIntervals {
		displayName := interval.Name()
		metaName := interval.MetadataName()
		if displayName == "" || local[displayName] {
			continue
		}
		if metaName == "" {
			slog.Warn("skipping prune: time interval has no metadata.name", "name", displayName)
			continue
		}
		if delErr := pruneClient.Delete(ctx, metaName, metav1.DeleteOptions{}); delErr != nil {
			slog.Error("unable to remove time interval with no local file", "name", displayName, "err", delErr)
			continue
		}
	}

	return uploaded, nil
}

// upsertTimeInterval creates the time interval resource if it does not already
// exist, or updates it (carrying over the current resourceVersion) if it does.
func upsertTimeInterval(ctx context.Context, client dynamic.ResourceInterface, name string, obj *unstructured.Unstructured) error {
	existing, err := client.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		if !apierrors.IsNotFound(err) {
			return fmt.Errorf("unable to check for existing time interval %q: %w", name, err)
		}
		// Grafana derives metadata.name from spec.name server-side on creation;
		// sending it in the POST body causes a "metadata.name should be empty" error.
		obj.SetName("")
		_, err = client.Create(ctx, obj, metav1.CreateOptions{})
		return err
	}

	obj.SetResourceVersion(existing.GetResourceVersion())
	_, err = client.Update(ctx, obj, metav1.UpdateOptions{})
	return err
}
