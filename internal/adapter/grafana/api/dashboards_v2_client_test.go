package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/esnet/gdg/internal/adapter/grafana/core"
	configDomain "github.com/esnet/gdg/internal/config/config_domain"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/dynamic"
)

// authMode selects which authentication the test's GrafanaConfig simulates.
type authMode int

const (
	authToken authMode = iota
	authAnonymous
	authBasic
)

// newTestDashboardService builds a minimal DashboardServiceImpl pointed at a
// fake Grafana server, with no config file / viper involvement.
func newTestDashboardService(t *testing.T, serverURL string, mode authMode) *DashboardServiceImpl {
	t.Helper()

	grafanaConf := &configDomain.GrafanaConfig{
		URL:              serverURL,
		OrganizationName: "Main Org.",
	}
	switch mode {
	case authToken:
		grafanaConf.Apply(configDomain.WithSecureAuth(configDomain.SecureModel{Token: "glsa_faketoken"}))
	case authBasic:
		grafanaConf.UserName = "admin"
		grafanaConf.Apply(configDomain.WithSecureAuth(configDomain.SecureModel{Password: "admin"}))
	case authAnonymous:
		// no token, no username/password -- IsBasicAuth() and GetAPIToken()
		// are both false, matching a real anonymous-access config.
	}

	gdgConfig := &configDomain.GDGAppConfiguration{
		ViperConfig: viper.New(),
		ContextName: "test",
		Contexts: map[string]*configDomain.GrafanaConfig{
			"test": grafanaConf,
		},
		Global: &configDomain.AppGlobals{RetryCount: 1, RetryDelay: "5ms"},
	}

	return &DashboardServiceImpl{
		Service: core.Service{
			GdgConfig:   gdgConfig,
			GrafanaConf: grafanaConf,
		},
	}
}

// TestK8sNamespace_TokenAuth_ResolvesViaCurrentOrg verifies that, for token
// auth, k8sNamespace resolves the namespace from the token's own /api/org
// identity (which works for service account tokens) instead of the legacy
// /api/user/orgs by-name lookup (which does not). A token belonging to org 2
// must resolve to "org-2", not silently fall back to "default".
func TestK8sNamespace_TokenAuth_ResolvesViaCurrentOrg(t *testing.T) {
	var userOrgsHit bool

	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 2, "name": "Second Org"})
	})
	// A token can't use /api/user/orgs reliably; simulate that by failing it.
	// If k8sNamespace still depends on this for token auth, the test below
	// will observe the wrong ("default") namespace.
	mux.HandleFunc("/api/user/orgs", func(w http.ResponseWriter, r *http.Request) {
		userOrgsHit = true
		w.WriteHeader(http.StatusForbidden)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	svc := newTestDashboardService(t, server.URL, authToken)

	ns := svc.K8sNamespace()

	assert.Equal(t, "org-2", ns, "token belonging to org 2 must resolve to the org-2 namespace")
	assert.False(t, userOrgsHit, "token auth must not depend on the user-session /api/user/orgs endpoint")
}

// TestK8sNamespace_TokenAuth_DefaultOrg verifies the common case: a token
// belonging to org 1 resolves to "default".
func TestK8sNamespace_TokenAuth_DefaultOrg(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": "Main Org."})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	svc := newTestDashboardService(t, server.URL, authToken)

	require.Equal(t, "default", svc.K8sNamespace())
}

// TestK8sNamespace_Anonymous_ResolvesViaCurrentOrg verifies that anonymous
// access (no token, no basic auth) resolves the namespace via /api/org, the
// same way token auth does, instead of the by-name /api/user/orgs lookup
// that anonymous requests can't use either. This is the exact failure mode
// seen against a real server: an anonymous context configured for a
// non-default org ("Public", org 2) was requesting the "default" namespace
// (org 1) instead, and the App Platform rejected it outright rather than
// silently returning the wrong org's dashboards.
func TestK8sNamespace_Anonymous_ResolvesViaCurrentOrg(t *testing.T) {
	var userOrgsHit bool

	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 2, "name": "Public"})
	})
	mux.HandleFunc("/api/user/orgs", func(w http.ResponseWriter, r *http.Request) {
		userOrgsHit = true
		w.WriteHeader(http.StatusUnauthorized)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	svc := newTestDashboardService(t, server.URL, authAnonymous)

	ns := svc.K8sNamespace()

	assert.Equal(t, "org-2", ns, "anonymous access scoped to org 2 must resolve to the org-2 namespace")
	assert.False(t, userOrgsHit, "anonymous access must not depend on the user-session /api/user/orgs endpoint")
}

// TestK8sNamespace_BasicAuth_UsesConfiguredOrgName verifies that basic/admin
// auth still resolves the namespace by looking up the configured
// organization_name via /api/user/orgs, unchanged from before -- basic auth
// is the one mode that can actually switch orgs, so the by-name lookup is
// still correct and preferred there.
func TestK8sNamespace_BasicAuth_UsesConfiguredOrgName(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/user/orgs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"orgId": 3, "name": "Main Org."},
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	svc := newTestDashboardService(t, server.URL, authBasic)

	assert.Equal(t, "org-3", svc.K8sNamespace())
}

// ---------------------------------------------------------------------------
// dashboardV2Client discovery tests
// ---------------------------------------------------------------------------

// TestDashboardV2Client_UsesDescriptor verifies that dashboardV2Client delegates
// to K8sResourceClient(DashboardDescriptor) and therefore uses the version
// discovered from GET /apis rather than a hardcoded fallback.
func TestDashboardV2Client_UsesDescriptor(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": "Main Org."})
	})
	mux.HandleFunc("/apis", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"groups": []map[string]any{
				{
					"name":             "dashboard.grafana.app",
					"versions":         []map[string]any{{"version": "vFuture", "groupVersion": "dashboard.grafana.app/vFuture"}},
					"preferredVersion": map[string]any{"version": "vFuture"},
				},
			},
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	svc := newTestDashboardService(t, server.URL, authToken)

	_, _, apiVersion, err := svc.dashboardV2Client()

	require.NoError(t, err)
	assert.Equal(t, "dashboard.grafana.app/vFuture", apiVersion,
		"dashboardV2Client must use the discovered version, not the hardcoded fallback")
}

// TestDashboardV2Client_FallsBackOnDiscoveryFailure verifies that when discovery
// fails, dashboardV2Client falls back to DashboardV2Version.
func TestDashboardV2Client_FallsBackOnDiscoveryFailure(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": "Main Org."})
	})
	mux.HandleFunc("/apis", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	svc := newTestDashboardService(t, server.URL, authToken)

	_, _, apiVersion, err := svc.dashboardV2Client()

	require.NoError(t, err)
	assert.Equal(t, "dashboard.grafana.app/v2", apiVersion,
		"dashboardV2Client must fall back to DashboardV2Version when discovery fails")
}

// ---------------------------------------------------------------------------
// stubResourceClient — minimal dynamic.ResourceInterface for unit testing
// upsertDashboardV2 without pulling in k8s.io/client-go/dynamic/fake (which
// introduces a structured-merge-diff/v7 transitive dependency that conflicts
// with the v6 pin in this module's go.mod).
// ---------------------------------------------------------------------------

type stubResourceClient struct {
	store map[string]*unstructured.Unstructured
}

func newStubClient(existing ...*unstructured.Unstructured) *stubResourceClient {
	s := &stubResourceClient{store: make(map[string]*unstructured.Unstructured)}
	for _, obj := range existing {
		s.store[obj.GetName()] = obj.DeepCopy()
	}
	return s
}

func (s *stubResourceClient) Get(_ context.Context, name string, _ metav1.GetOptions, _ ...string) (*unstructured.Unstructured, error) {
	obj, ok := s.store[name]
	if !ok {
		return nil, apierrors.NewNotFound(schema.GroupResource{Group: "dashboard.grafana.app", Resource: "dashboards"}, name)
	}
	return obj.DeepCopy(), nil
}

func (s *stubResourceClient) Create(_ context.Context, obj *unstructured.Unstructured, _ metav1.CreateOptions, _ ...string) (*unstructured.Unstructured, error) {
	name := obj.GetName()
	if _, exists := s.store[name]; exists {
		return nil, apierrors.NewAlreadyExists(schema.GroupResource{Group: "dashboard.grafana.app", Resource: "dashboards"}, name)
	}
	s.store[name] = obj.DeepCopy()
	return obj.DeepCopy(), nil
}

func (s *stubResourceClient) Update(_ context.Context, obj *unstructured.Unstructured, _ metav1.UpdateOptions, _ ...string) (*unstructured.Unstructured, error) {
	name := obj.GetName()
	s.store[name] = obj.DeepCopy()
	return obj.DeepCopy(), nil
}

func (s *stubResourceClient) UpdateStatus(_ context.Context, _ *unstructured.Unstructured, _ metav1.UpdateOptions) (*unstructured.Unstructured, error) {
	panic("UpdateStatus not expected in upsertDashboardV2 tests")
}
func (s *stubResourceClient) Delete(_ context.Context, _ string, _ metav1.DeleteOptions, _ ...string) error {
	panic("Delete not expected in upsertDashboardV2 tests")
}
func (s *stubResourceClient) DeleteCollection(_ context.Context, _ metav1.DeleteOptions, _ metav1.ListOptions) error {
	panic("DeleteCollection not expected in upsertDashboardV2 tests")
}
func (s *stubResourceClient) List(_ context.Context, _ metav1.ListOptions) (*unstructured.UnstructuredList, error) {
	panic("List not expected in upsertDashboardV2 tests")
}
func (s *stubResourceClient) Watch(_ context.Context, _ metav1.ListOptions) (watch.Interface, error) {
	panic("Watch not expected in upsertDashboardV2 tests")
}
func (s *stubResourceClient) Patch(_ context.Context, _ string, _ types.PatchType, _ []byte, _ metav1.PatchOptions, _ ...string) (*unstructured.Unstructured, error) {
	panic("Patch not expected in upsertDashboardV2 tests")
}
func (s *stubResourceClient) Apply(_ context.Context, _ string, _ *unstructured.Unstructured, _ metav1.ApplyOptions, _ ...string) (*unstructured.Unstructured, error) {
	panic("Apply not expected in upsertDashboardV2 tests")
}
func (s *stubResourceClient) ApplyStatus(_ context.Context, _ string, _ *unstructured.Unstructured, _ metav1.ApplyOptions) (*unstructured.Unstructured, error) {
	panic("ApplyStatus not expected in upsertDashboardV2 tests")
}

var _ dynamic.ResourceInterface = (*stubResourceClient)(nil)

func makeTestDashboard(name, title, resourceVersion string) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{}
	obj.SetNamespace("default")
	obj.SetName(name)
	unstructured.SetNestedField(obj.Object, title, "spec", "title")
	if resourceVersion != "" {
		obj.SetResourceVersion(resourceVersion)
	}
	return obj
}

// ---------------------------------------------------------------------------
// upsertDashboardV2 unit tests
// ---------------------------------------------------------------------------

func TestUpsertDashboardV2_NewDashboard(t *testing.T) {
	stub := newStubClient()
	obj := makeTestDashboard("test-1", "my-dashboard", "")

	err := upsertDashboardV2(context.Background(), stub, obj)
	require.NoError(t, err)

	stored := stub.store["test-1"]
	require.NotNil(t, stored)
	title, found, err := unstructured.NestedString(
		stored.Object, "spec", "title",
	)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "my-dashboard", title)
}

func TestUpsertDashboardV2_ExistingDashboard(t *testing.T) {
	existing := makeTestDashboard("test-1", "my-cool-dashboard", "rv-1")
	stub := newStubClient(existing)

	obj := makeTestDashboard("test-1", "my-dashboard", "")

	err := upsertDashboardV2(context.Background(), stub, obj)
	require.NoError(t, err)

	stored := stub.store["test-1"]
	require.NotNil(t, stored)
	title, found, err := unstructured.NestedString(
		stored.Object, "spec", "title",
	)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "my-dashboard", title)
}
