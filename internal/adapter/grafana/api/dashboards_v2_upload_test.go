package api

// Unit tests for uploadDashboardsV2 — the orchestrator that calls upsertDashboardV2
// for each file. These tests use a fake httptest.Server that speaks both the Grafana
// REST API (/api/org, /api/search, /apis discovery) and the K8s-style dashboard API
// (/apis/dashboard.grafana.app/v2/...), eliminating any Docker dependency.
//
// The tests specifically cover the overwrite scenario from issue #666: re-uploading
// dashboards that already exist on the server must update them, not error silently.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/esnet/gdg/internal/adapter/grafana/core"
	"github.com/esnet/gdg/internal/adapter/grafana/resources"
	"github.com/esnet/gdg/internal/adapter/storage"
	configDomain "github.com/esnet/gdg/internal/config/config_domain"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Fake App Platform server for uploadDashboardsV2 tests
// ---------------------------------------------------------------------------

// dashboardStore is a thread-safe in-memory store for the fake server.
type dashboardStore struct {
	mu         sync.Mutex
	items      map[string]map[string]any // name → raw object
	getCalls   map[string]int
	createCalls map[string]int
	updateCalls map[string]int
}

func newDashboardStore(existing ...string) *dashboardStore {
	s := &dashboardStore{
		items:        make(map[string]map[string]any),
		getCalls:     make(map[string]int),
		createCalls:  make(map[string]int),
		updateCalls:  make(map[string]int),
	}
	for _, name := range existing {
		s.items[name] = serverDashboardObj(name, "rv-existing")
	}
	return s
}

// serverDashboardObj returns a minimal K8s-style dashboard object as the fake
// server would return it. The apiVersion and kind fields are required by the
// K8s dynamic client to decode the response correctly.
func serverDashboardObj(name, resourceVersion string) map[string]any {
	return map[string]any{
		"apiVersion": "dashboard.grafana.app/v2",
		"kind":       "Dashboard",
		"metadata": map[string]any{
			"name":            name,
			"namespace":       "default",
			"resourceVersion": resourceVersion,
		},
		"spec": map[string]any{"title": "Existing " + name},
	}
}

// uploadDashboardV2Server returns an httptest.Server that fakes all endpoints
// that uploadDashboardsV2 touches, backed by store. The returned server must
// be closed by the caller (or via t.Cleanup).
func uploadDashboardV2Server(t *testing.T, store *dashboardStore) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	// /api/org — used by K8sNamespace to resolve the namespace.
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": "Main Org."})
	})

	// /api/search — used by ListFolders (called by GetFolderNameUIDMap).
	// Return an empty array: no folders exist, so every dashboard lands in General.
	mux.HandleFunc("/api/search", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]any{})
	})

	// /apis — API group discovery used by DiscoverAPIGroupVersion.
	mux.HandleFunc("/apis", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apis" {
			// Let the more specific dashboard handler below take over.
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"groups": []any{
				map[string]any{
					"name":             "dashboard.grafana.app",
					"preferredVersion": map[string]any{"version": "v2"},
				},
			},
		})
	})

	// /apis/dashboard.grafana.app/v2/namespaces/default/dashboards[/<name>]
	// Handles GET (single), POST (create), PUT (update).
	mux.HandleFunc("/apis/dashboard.grafana.app/", func(w http.ResponseWriter, r *http.Request) {
		// Extract the resource name from the path, if any.
		// Path shape: /apis/dashboard.grafana.app/v2/namespaces/default/dashboards[/<name>]
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/apis/dashboard.grafana.app/"), "/")
		// parts: ["v2", "namespaces", "default", "dashboards"] or [..., "dashboards", "<name>"]
		var name string
		for i, p := range parts {
			if p == "dashboards" && i+1 < len(parts) {
				name = parts[i+1]
				break
			}
		}

		store.mu.Lock()
		defer store.mu.Unlock()

		switch r.Method {
		case http.MethodGet:
			store.getCalls[name]++
			obj, exists := store.items[name]
			if !exists {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"kind":       "Status",
					"apiVersion": "v1",
					"status":     "Failure",
					"message":    fmt.Sprintf("dashboards.dashboard.grafana.app %q not found", name),
					"reason":     "NotFound",
					"code":       404,
				})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(obj)

		case http.MethodPost:
			// POST goes to the collection URL, so extract name from body.
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			bodyName := ""
			if meta, ok := body["metadata"].(map[string]any); ok {
				bodyName, _ = meta["name"].(string)
			}
			store.createCalls[bodyName]++
			if _, exists := store.items[bodyName]; exists {
				// AlreadyExists — should not happen in LBYL flow
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(map[string]any{"reason": "AlreadyExists", "code": 409})
				return
			}
			if meta, ok := body["metadata"].(map[string]any); ok {
				meta["resourceVersion"] = "rv-new"
			}
			store.items[bodyName] = body
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(body)

		case http.MethodPut:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			// Prefer name from URL; fall back to body metadata.
			bodyName := name
			if bodyName == "" {
				if meta, ok := body["metadata"].(map[string]any); ok {
					bodyName, _ = meta["name"].(string)
				}
			}
			store.updateCalls[bodyName]++
			if meta, ok := body["metadata"].(map[string]any); ok {
				meta["resourceVersion"] = "rv-updated"
			}
			store.items[bodyName] = body
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)

		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

// ---------------------------------------------------------------------------
// newUploadTestService builds a DashboardServiceImpl fully wired for
// uploadDashboardsV2 tests: Resources and Storage are set so the folder-path
// resolution and storage.GetPrefix() calls do not panic.
// ---------------------------------------------------------------------------

func newUploadTestService(t *testing.T, serverURL string) *DashboardServiceImpl {
	t.Helper()
	grafanaConf := &configDomain.GrafanaConfig{
		URL:              serverURL,
		OrganizationName: "Main Org.",
	}
	grafanaConf.Apply(configDomain.WithSecureAuth(configDomain.SecureModel{Token: "glsa_faketoken"}))

	gdgConfig := &configDomain.GDGAppConfiguration{
		ViperConfig: viper.New(),
		ContextName: "test",
		Contexts:    map[string]*configDomain.GrafanaConfig{"test": grafanaConf},
		Global:      &configDomain.AppGlobals{RetryCount: 1, RetryDelay: "5ms"},
	}

	svc := core.Service{
		GdgConfig:   gdgConfig,
		GrafanaConf: grafanaConf,
		Resources:   resources.NewHelpers(),
		Storage:     storage.NewLocalStorage(context.Background()),
	}
	return &DashboardServiceImpl{Service: svc}
}

// ---------------------------------------------------------------------------
// v2 fixture builders for uploadDashboardsV2 tests
// ---------------------------------------------------------------------------

// v2UploadJSON returns a minimal DashboardV2Gdg JSON envelope that
// uploadDashboardsV2 can unmarshal and upload. The folder annotation is left
// empty so it lands in the General (root) folder, avoiding ListFolders
// dependencies.
func v2UploadJSON(name, title string) []byte {
	return []byte(fmt.Sprintf(`{
		"gdg_api_version": "dashboard.grafana.app/v2",
		"nested_path": "General",
		"resource": {
			"apiVersion": "dashboard.grafana.app/v2",
			"kind": "Dashboard",
			"metadata": {
				"name": %q,
				"namespace": "default",
				"resourceVersion": "rv-stale",
				"uid": "some-k8s-uid",
				"generation": 2,
				"labels": {
					"grafana.app/deprecatedInternalID": "9999999999999"
				}
			},
			"spec": {"title": %q}
		}
	}`, name, title))
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

// TestUploadDashboardsV2_CreatesNewDashboard verifies that a dashboard that
// does not yet exist on the server is created (not updated).
func TestUploadDashboardsV2_CreatesNewDashboard(t *testing.T) {
	store := newDashboardStore() // empty — no pre-existing dashboards
	server := uploadDashboardV2Server(t, store)
	svc := newUploadTestService(t, server.URL)

	files := map[string][]byte{
		"org_main-org/dashboards/General/my-dash.json": v2UploadJSON("new-dash", "New Dashboard"),
	}

	uploaded, err := svc.uploadDashboardsV2(nil, files)
	require.NoError(t, err)
	assert.Len(t, uploaded, 1)

	store.mu.Lock()
	defer store.mu.Unlock()
	assert.Equal(t, 1, store.getCalls["new-dash"], "must check existence with GET")
	assert.Equal(t, 1, store.createCalls["new-dash"], "must create a new dashboard")
	assert.Equal(t, 0, store.updateCalls["new-dash"], "must not call Update for a new dashboard")
}

// TestUploadDashboardsV2_OverwritesExistingDashboard is the regression test for
// issue #666. When a dashboard already exists on the server, uploadDashboardsV2
// must update it rather than attempting to create it and failing with a Conflict
// error on the grafana.app/deprecatedInternalID label.
func TestUploadDashboardsV2_OverwritesExistingDashboard(t *testing.T) {
	store := newDashboardStore("existing-dash") // pre-seed the server
	server := uploadDashboardV2Server(t, store)
	svc := newUploadTestService(t, server.URL)

	files := map[string][]byte{
		"org_main-org/dashboards/General/existing.json": v2UploadJSON("existing-dash", "Updated Title"),
	}

	uploaded, err := svc.uploadDashboardsV2(nil, files)
	require.NoError(t, err)
	assert.Len(t, uploaded, 1,
		"re-uploading an existing dashboard must succeed, not silently fail with count=0")

	store.mu.Lock()
	defer store.mu.Unlock()
	assert.Equal(t, 1, store.getCalls["existing-dash"], "must check existence with GET")
	assert.Equal(t, 0, store.createCalls["existing-dash"], "must not call Create for an existing dashboard")
	assert.Equal(t, 1, store.updateCalls["existing-dash"], "must call Update for an existing dashboard")
}

// TestUploadDashboardsV2_StripsDeprecatedInternalIDLabel verifies that the
// grafana.app/deprecatedInternalID label is removed from the object before it
// is sent to the server. The store inspects the PUT body to confirm this.
func TestUploadDashboardsV2_StripsDeprecatedInternalIDLabel(t *testing.T) {
	store := newDashboardStore("label-dash")
	var capturedBody map[string]any
	var captureMu sync.Mutex

	// Wrap the standard server with an interceptor on PUT.
	mux := http.NewServeMux()
	innerServer := uploadDashboardV2Server(t, store)
	innerServer.Close() // we'll build our own with the interceptor

	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": "Main Org."})
	})
	mux.HandleFunc("/api/search", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]any{})
	})
	mux.HandleFunc("/apis", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apis" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"groups": []any{
				map[string]any{
					"name":             "dashboard.grafana.app",
					"preferredVersion": map[string]any{"version": "v2"},
				},
			},
		})
	})
	mux.HandleFunc("/apis/dashboard.grafana.app/", func(w http.ResponseWriter, r *http.Request) {
		store.mu.Lock()
		defer store.mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			obj := map[string]any{
				"apiVersion": "dashboard.grafana.app/v2",
				"kind":       "Dashboard",
				"metadata": map[string]any{
					"name":            "label-dash",
					"namespace":       "default",
					"resourceVersion": "rv-1",
				},
				"spec": map[string]any{"title": "Original"},
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(obj)
		case http.MethodPut:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			captureMu.Lock()
			capturedBody = body
			captureMu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
		default:
			http.Error(w, "unexpected", http.StatusMethodNotAllowed)
		}
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	svc := newUploadTestService(t, server.URL)
	files := map[string][]byte{
		"org_main-org/dashboards/General/label.json": v2UploadJSON("label-dash", "Updated"),
	}

	uploaded, err := svc.uploadDashboardsV2(nil, files)
	require.NoError(t, err)
	assert.Len(t, uploaded, 1)

	captureMu.Lock()
	defer captureMu.Unlock()
	require.NotNil(t, capturedBody, "PUT body must have been captured")
	meta, _ := capturedBody["metadata"].(map[string]any)
	require.NotNil(t, meta)
	labels, _ := meta["labels"].(map[string]any)
	assert.NotContains(t, labels, "grafana.app/deprecatedInternalID",
		"sanitizeForApply must strip grafana.app/deprecatedInternalID before upload")
}

// TestUploadDashboardsV2_MultipleFiles_MixOfNewAndExisting verifies that
// uploadDashboardsV2 correctly handles a batch that contains both new dashboards
// (should be created) and existing ones (should be updated).
func TestUploadDashboardsV2_MultipleFiles_MixOfNewAndExisting(t *testing.T) {
	store := newDashboardStore("existing-a", "existing-b")
	server := uploadDashboardV2Server(t, store)
	svc := newUploadTestService(t, server.URL)

	files := map[string][]byte{
		"org_main-org/dashboards/General/new.json":        v2UploadJSON("new-c", "New C"),
		"org_main-org/dashboards/General/existing-a.json": v2UploadJSON("existing-a", "Updated A"),
		"org_main-org/dashboards/General/existing-b.json": v2UploadJSON("existing-b", "Updated B"),
	}

	uploaded, err := svc.uploadDashboardsV2(nil, files)
	require.NoError(t, err)
	assert.Len(t, uploaded, 3, "all three dashboards (1 new + 2 existing) must succeed")

	store.mu.Lock()
	defer store.mu.Unlock()
	assert.Equal(t, 1, store.createCalls["new-c"])
	assert.Equal(t, 0, store.updateCalls["new-c"])
	assert.Equal(t, 1, store.updateCalls["existing-a"])
	assert.Equal(t, 0, store.createCalls["existing-a"])
	assert.Equal(t, 1, store.updateCalls["existing-b"])
	assert.Equal(t, 0, store.createCalls["existing-b"])
}
