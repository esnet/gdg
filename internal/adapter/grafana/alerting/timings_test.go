package alerting

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/esnet/gdg/internal/adapter/storage"
	"github.com/esnet/gdg/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// timeIntervalServer fakes the App Platform list contract for time intervals.
func timeIntervalServer(t *testing.T, items []map[string]any) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": "Main Org."})
	})
	mux.HandleFunc("/apis/notifications.alerting.grafana.app/v1beta1/namespaces/default/timeintervals", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"apiVersion": "notifications.alerting.grafana.app/v1beta1",
			"kind":       "TimeIntervalList",
			"metadata":   map[string]any{},
			"items":      items,
		})
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

// timeIntervalItem builds a fake K8s TimeInterval object matching Grafana's
// real API shape: metadata.name is base64-encoded, spec.name is human-readable.
func timeIntervalItem(name string, intervalCount int) map[string]any {
	intervals := make([]any, intervalCount)
	for i := range intervals {
		intervals[i] = map[string]any{"weekdays": []any{fmt.Sprintf("day-%d", i)}}
	}
	return map[string]any{
		"kind":       "TimeInterval",
		"apiVersion": "notifications.alerting.grafana.app/v1beta1",
		"metadata": map[string]any{
			"name":      base64Name(name), // Grafana encodes metadata.name as base64
			"namespace": "default",
		},
		"spec": map[string]any{
			"name":           name, // human-readable display name
			"time_intervals": intervals,
		},
	}
}

// base64Name simulates Grafana's base64 encoding of time interval names.
func base64Name(name string) string {
	encoded := base64.RawURLEncoding.EncodeToString([]byte(name))
	return encoded
}

func TestListAlertTimings_ReturnsAll(t *testing.T) {
	items := []map[string]any{
		timeIntervalItem("after-hours", 2),
		timeIntervalItem("weekends", 1),
	}
	server := timeIntervalServer(t, items)
	svc := newTestAlertingService(t, server.URL)

	result, err := svc.ListAlertTimings("")

	require.NoError(t, err)
	require.Len(t, result, 2)
	assert.Equal(t, "after-hours", result[0].Name())
	assert.Equal(t, 2, result[0].IntervalCount())
	assert.Equal(t, domain.GdgTimeIntervalApiVersion, result[0].GdgApiVersion)
	assert.Equal(t, "weekends", result[1].Name())
}

func TestListAlertTimings_Empty(t *testing.T) {
	server := timeIntervalServer(t, []map[string]any{})
	svc := newTestAlertingService(t, server.URL)

	result, err := svc.ListAlertTimings("")

	require.NoError(t, err)
	assert.Empty(t, result)
}

func TestListAlertTimings_FiltersByName(t *testing.T) {
	items := []map[string]any{
		timeIntervalItem("after-hours", 2),
		timeIntervalItem("weekends", 1),
	}
	server := timeIntervalServer(t, items)
	svc := newTestAlertingService(t, server.URL)

	result, err := svc.ListAlertTimings("weekends")

	require.NoError(t, err)
	require.Len(t, result, 1)
	assert.Equal(t, "weekends", result[0].Name())
}

func TestListAlertTimings_NameFilterNoMatch(t *testing.T) {
	items := []map[string]any{timeIntervalItem("after-hours", 1)}
	server := timeIntervalServer(t, items)
	svc := newTestAlertingService(t, server.URL)

	result, err := svc.ListAlertTimings("does-not-exist")

	require.NoError(t, err)
	assert.Empty(t, result)
}

func TestDownloadAlertTimings_WritesOneFilePerInterval(t *testing.T) {
	items := []map[string]any{
		timeIntervalItem("after-hours", 2),
		timeIntervalItem("weekends", 1),
	}
	server := timeIntervalServer(t, items)
	svc := newTestAlertingService(t, server.URL)

	tmpDir := t.TempDir()
	svc.GrafanaConf.OutputPath = tmpDir
	svc.Storage = storage.NewLocalStorage(t.Context())

	files, err := svc.DownloadAlertTimings("")

	require.NoError(t, err)
	require.Len(t, files, 2)

	expected := []string{
		filepath.Join(tmpDir, "org_main-org", "alerting-time-intervals", "after-hours.json"),
		filepath.Join(tmpDir, "org_main-org", "alerting-time-intervals", "weekends.json"),
	}
	assert.ElementsMatch(t, expected, files)

	for _, f := range files {
		raw, readErr := os.ReadFile(f)
		require.NoError(t, readErr)
		var gdg domain.TimeIntervalGdg
		require.NoError(t, json.Unmarshal(raw, &gdg))
		assert.Equal(t, domain.GdgTimeIntervalApiVersion, gdg.GdgApiVersion)
		assert.NotEmpty(t, gdg.Name())
	}
}

func TestDownloadAlertTimings_FiltersByName(t *testing.T) {
	items := []map[string]any{
		timeIntervalItem("after-hours", 2),
		timeIntervalItem("weekends", 1),
	}
	server := timeIntervalServer(t, items)
	svc := newTestAlertingService(t, server.URL)

	tmpDir := t.TempDir()
	svc.GrafanaConf.OutputPath = tmpDir
	svc.Storage = storage.NewLocalStorage(t.Context())

	files, err := svc.DownloadAlertTimings("after-hours")

	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Contains(t, files[0], "after-hours.json")
}

// ---------------------------------------------------------------------------
// ClearAlertTimings
// ---------------------------------------------------------------------------

func timeIntervalClearServer(t *testing.T, items []map[string]any) (*httptest.Server, *[]string) {
	t.Helper()
	var deleted []string

	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": "Main Org."})
	})
	basePath := "/apis/notifications.alerting.grafana.app/v1beta1/namespaces/default/timeintervals"
	mux.HandleFunc(basePath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"apiVersion": "notifications.alerting.grafana.app/v1beta1",
			"kind":       "TimeIntervalList",
			"metadata":   map[string]any{},
			"items":      items,
		})
	})
	mux.HandleFunc(basePath+"/", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Path[len(basePath)+1:]
		if r.Method == http.MethodDelete {
			deleted = append(deleted, name)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		} else {
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server, &deleted
}

func TestClearAlertTimings_DeletesAll(t *testing.T) {
	items := []map[string]any{
		timeIntervalItem("after-hours", 2),
		timeIntervalItem("weekends", 1),
	}
	server, deleted := timeIntervalClearServer(t, items)
	svc := newTestAlertingService(t, server.URL)

	cleared, err := svc.ClearAlertTimings("")

	require.NoError(t, err)
	// cleared returns display names (spec.name); deleted records the base64 metadata.name from the URL
	assert.ElementsMatch(t, []string{"after-hours", "weekends"}, cleared)
	assert.ElementsMatch(t, []string{base64Name("after-hours"), base64Name("weekends")}, *deleted)
}

func TestClearAlertTimings_FiltersByName(t *testing.T) {
	items := []map[string]any{
		timeIntervalItem("after-hours", 2),
		timeIntervalItem("weekends", 1),
	}
	server, deleted := timeIntervalClearServer(t, items)
	svc := newTestAlertingService(t, server.URL)

	cleared, err := svc.ClearAlertTimings("after-hours")

	require.NoError(t, err)
	assert.Equal(t, []string{"after-hours"}, cleared)
	assert.Equal(t, []string{base64Name("after-hours")}, *deleted)
}

func TestClearAlertTimings_Empty(t *testing.T) {
	server, _ := timeIntervalClearServer(t, []map[string]any{})
	svc := newTestAlertingService(t, server.URL)

	cleared, err := svc.ClearAlertTimings("")

	require.NoError(t, err)
	assert.Empty(t, cleared)
}

// ---------------------------------------------------------------------------
// UploadAlertTimings
// ---------------------------------------------------------------------------

type timeIntervalState struct {
	mu      sync.Mutex
	items   map[string]map[string]any
	created []string
	updated []string
	deleted []string
}

func newTimeIntervalState(initial []map[string]any) *timeIntervalState {
	items := make(map[string]map[string]any, len(initial))
	for _, item := range initial {
		md, _ := item["metadata"].(map[string]any)
		name, _ := md["name"].(string)
		items[name] = item
	}
	return &timeIntervalState{items: items}
}

func (s *timeIntervalState) server(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": "Main Org."})
	})
	basePath := "/apis/notifications.alerting.grafana.app/v1beta1/namespaces/default/timeintervals"
	mux.HandleFunc(basePath, func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			items := make([]map[string]any, 0, len(s.items))
			for _, item := range s.items {
				items = append(items, item)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"apiVersion": "notifications.alerting.grafana.app/v1beta1",
				"kind":       "TimeIntervalList",
				"metadata":   map[string]any{},
				"items":      items,
			})
		case http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			md, _ := body["metadata"].(map[string]any)
			name, _ := md["name"].(string)
			// Simulate Grafana: if metadata.name is empty, derive it from spec.name (base64).
			if name == "" {
				spec, _ := body["spec"].(map[string]any)
				specName, _ := spec["name"].(string)
				name = base64Name(specName)
				if md == nil {
					md = map[string]any{}
				}
				md["name"] = name
				body["metadata"] = md
			}
			s.items[name] = body
			s.created = append(s.created, name)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc(basePath+"/", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		name := r.URL.Path[len(basePath)+1:]
		switch r.Method {
		case http.MethodGet:
			item, ok := s.items[name]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"kind": "Status", "status": "Failure", "reason": "NotFound", "code": 404,
				})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(item)
		case http.MethodPut:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			s.items[name] = body
			s.updated = append(s.updated, name)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
		case http.MethodDelete:
			delete(s.items, name)
			s.deleted = append(s.deleted, name)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func writeTimeIntervalFile(t *testing.T, svc *serviceImpl, name string, intervalCount int) {
	t.Helper()
	gdg := &domain.TimeIntervalGdg{
		// timeIntervalItem sets metadata.name to base64 and spec.name to the display name,
		// matching what Grafana's App Platform API actually returns.
		Resource:      timeIntervalItem(name, intervalCount),
		GdgApiVersion: domain.GdgTimeIntervalApiVersion,
	}
	raw, err := json.Marshal(gdg)
	require.NoError(t, err)
	// File is named after spec.name (human-readable), not metadata.name (base64).
	filePath := svc.Resources.BuildResourcePath(svc.GrafanaConf, name, domain.TimeIntervalResource, true, false)
	require.NoError(t, svc.Storage.WriteFile(filePath, raw))
}

func newTestUploadTimingsService(t *testing.T, serverURL string) *serviceImpl {
	t.Helper()
	svc := newTestAlertingService(t, serverURL)
	svc.GrafanaConf.OutputPath = t.TempDir()
	svc.Storage = storage.NewLocalStorage(t.Context())
	return svc
}

func TestUploadAlertTimings_CreatesNew(t *testing.T) {
	state := newTimeIntervalState(nil)
	server := state.server(t)
	svc := newTestUploadTimingsService(t, server.URL)

	writeTimeIntervalFile(t, svc, "after-hours", 2)

	uploaded, err := svc.UploadAlertTimings("")

	require.NoError(t, err)
	// uploaded returns human-readable spec.name values
	assert.Equal(t, []string{"after-hours"}, uploaded)
	// state.created records the base64 metadata.name from the K8s POST body
	assert.Equal(t, []string{base64Name("after-hours")}, state.created)
	assert.Empty(t, state.updated)
}

func TestUploadAlertTimings_UpdatesExisting(t *testing.T) {
	state := newTimeIntervalState([]map[string]any{
		timeIntervalItem("after-hours", 1),
	})
	server := state.server(t)
	svc := newTestUploadTimingsService(t, server.URL)

	writeTimeIntervalFile(t, svc, "after-hours", 2)

	uploaded, err := svc.UploadAlertTimings("")

	require.NoError(t, err)
	assert.Equal(t, []string{"after-hours"}, uploaded)
	assert.Empty(t, state.created)
	// state.updated records the base64 metadata.name from the K8s PUT URL path
	assert.Equal(t, []string{base64Name("after-hours")}, state.updated)
}

func TestUploadAlertTimings_FiltersByName(t *testing.T) {
	state := newTimeIntervalState(nil)
	server := state.server(t)
	svc := newTestUploadTimingsService(t, server.URL)

	writeTimeIntervalFile(t, svc, "after-hours", 2)
	writeTimeIntervalFile(t, svc, "weekends", 1)

	uploaded, err := svc.UploadAlertTimings("after-hours")

	require.NoError(t, err)
	assert.Equal(t, []string{"after-hours"}, uploaded)
	assert.Equal(t, []string{base64Name("after-hours")}, state.created)
}

func TestUploadAlertTimings_PrunesServerIntervalsNotInStorage(t *testing.T) {
	state := newTimeIntervalState([]map[string]any{
		timeIntervalItem("keep-me", 1),
		timeIntervalItem("remove-me", 1),
	})
	server := state.server(t)
	svc := newTestUploadTimingsService(t, server.URL)

	writeTimeIntervalFile(t, svc, "keep-me", 1)

	uploaded, err := svc.UploadAlertTimings("")

	require.NoError(t, err)
	assert.Equal(t, []string{"keep-me"}, uploaded)
	// state.deleted records the base64 metadata.name used in the K8s DELETE URL
	assert.Equal(t, []string{base64Name("remove-me")}, state.deleted)
	_, stillExists := state.items[base64Name("remove-me")]
	assert.False(t, stillExists)
	_, keptExists := state.items[base64Name("keep-me")]
	assert.True(t, keptExists)
}

func TestUploadAlertTimings_PruneRespectsNameFilter(t *testing.T) {
	state := newTimeIntervalState([]map[string]any{
		timeIntervalItem("orphan-in-scope", 1),
		timeIntervalItem("orphan-out-of-scope", 1),
	})
	server := state.server(t)
	svc := newTestUploadTimingsService(t, server.URL)
	svc.Resources.BuildResourceFolder(svc.GrafanaConf, "", domain.TimeIntervalResource, true, false)

	uploaded, err := svc.UploadAlertTimings("orphan-in-scope")

	require.NoError(t, err)
	assert.Empty(t, uploaded)
	assert.Equal(t, []string{base64Name("orphan-in-scope")}, state.deleted)
	_, stillExists := state.items[base64Name("orphan-out-of-scope")]
	assert.True(t, stillExists, "intervals outside the name filter must not be pruned")
}

// ---------------------------------------------------------------------------
// Manifest-driven version resolution tests
// ---------------------------------------------------------------------------

// writeTimeIntervalFileWithVersion writes a time interval file with a specific gdg_api_version.
func writeTimeIntervalFileWithVersion(t *testing.T, svc *serviceImpl, name string, intervalCount int, gdgApiVersion string) {
	t.Helper()
	gdg := &domain.TimeIntervalGdg{
		Resource:      timeIntervalItem(name, intervalCount),
		GdgApiVersion: gdgApiVersion,
	}
	raw, err := json.Marshal(gdg)
	require.NoError(t, err)
	filePath := svc.Resources.BuildResourcePath(svc.GrafanaConf, name, domain.TimeIntervalResource, true, false)
	require.NoError(t, svc.Storage.WriteFile(filePath, raw))
}

// TestUploadAlertTimings_ManifestVersionResolution verifies that when the
// manifest declares a version that the server no longer serves (v1alpha1),
// the upload uses the closest matching served version (v1beta1).
func TestUploadAlertTimings_ManifestVersionResolution(t *testing.T) {
	var capturedPaths []string
	var mu sync.Mutex

	// Server no longer serves v1alpha1 — only v1beta1; preferred is v1beta1.
	server := versionCapturingServer(t,
		[]string{"v1beta1"},
		"v1beta1",
		&capturedPaths,
		&mu,
	)
	svc := newTestUploadTimingsService(t, server.URL)

	manifestVersion := domain.TimeIntervalGroup + "/v1alpha1"
	writeTimeIntervalFileWithVersion(t, svc, "after-hours", 1, manifestVersion)

	uploaded, err := svc.UploadAlertTimings("")

	require.NoError(t, err)
	require.Equal(t, []string{"after-hours"}, uploaded)

	mu.Lock()
	defer mu.Unlock()
	for _, entry := range capturedPaths {
		if strings.Contains(entry, "POST:") && strings.Contains(entry, "timeintervals") {
			assert.Contains(t, entry, "/v1beta1/", "upload must use resolved version v1beta1, not manifest version v1alpha1")
			return
		}
	}
	t.Errorf("no time interval POST path captured; got: %v", capturedPaths)
}

// TestUploadAlertTimings_ExactManifestVersion verifies that when the manifest
// declares a version that the server still serves, it is used exactly.
func TestUploadAlertTimings_ExactManifestVersion(t *testing.T) {
	var capturedPaths []string
	var mu sync.Mutex

	server := versionCapturingServer(t,
		[]string{"v1beta1"},
		"v1beta1",
		&capturedPaths,
		&mu,
	)
	svc := newTestUploadTimingsService(t, server.URL)

	manifestVersion := domain.TimeIntervalGroup + "/v1beta1"
	writeTimeIntervalFileWithVersion(t, svc, "after-hours", 1, manifestVersion)

	uploaded, err := svc.UploadAlertTimings("")

	require.NoError(t, err)
	require.Equal(t, []string{"after-hours"}, uploaded)

	mu.Lock()
	defer mu.Unlock()
	for _, entry := range capturedPaths {
		if strings.Contains(entry, "POST:") && strings.Contains(entry, "timeintervals") {
			assert.Contains(t, entry, "/v1beta1/", "exact manifest version must be used as-is")
			return
		}
	}
	t.Errorf("no time interval POST path captured; got: %v", capturedPaths)
}
