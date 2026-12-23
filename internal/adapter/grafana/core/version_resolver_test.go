package core

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	configDomain "github.com/esnet/gdg/internal/config/config_domain"
	"github.com/esnet/gdg/internal/domain"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// capturingHandler is an slog.Handler that records log records for inspection.
type capturingHandler struct {
	records []slog.Record
}

func (h *capturingHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }
func (h *capturingHandler) Handle(_ context.Context, r slog.Record) error {
	h.records = append(h.records, r)
	return nil
}
func (h *capturingHandler) WithAttrs(attrs []slog.Attr) slog.Handler { return h }
func (h *capturingHandler) WithGroup(name string) slog.Handler       { return h }

func (h *capturingHandler) hasWarnContaining(substr string) bool {
	for _, r := range h.records {
		if r.Level == slog.LevelWarn && strings.Contains(r.Message, substr) {
			return true
		}
	}
	return false
}

// discoveryServer builds a minimal fake /apis endpoint serving the given versions.
func discoveryServer(t *testing.T, group, preferred string, served []string) *httptest.Server {
	t.Helper()
	versions := make([]map[string]any, len(served))
	for i, v := range served {
		versions[i] = map[string]any{"groupVersion": group + "/" + v, "version": v}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/apis", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"groups": []map[string]any{{
				"name":             group,
				"versions":         versions,
				"preferredVersion": map[string]any{"version": preferred},
			}},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// newMinimalService builds a Service with only GrafanaConf.URL set — enough
// for ResolveAPIVersion (which only needs to issue GET /apis).
func newMinimalService(grafanaURL string) Service {
	v := viper.New() // must be non-nil; IgnoreSSL calls GetViperConfig().GetBool(...)
	svc := Service{
		GrafanaConf: &configDomain.GrafanaConfig{URL: grafanaURL},
		GdgConfig:   &configDomain.GDGAppConfiguration{ViperConfig: v},
	}
	svc.InitDiscoveryCache()
	return svc
}

func TestVersionComponent(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"notifications.alerting.grafana.app/v1beta1", "v1beta1"},
		{"v1beta1", "v1beta1"},
		{"", ""},
		{"x/y/z", ""},
		{"group/", ""},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			require.Equal(t, tt.want, versionComponent(tt.input))
		})
	}
}

func TestResolveAPIVersion_DiscoveryFailure(t *testing.T) {
	// A Service pointing at an unreachable URL should fall back to FallbackVersion.
	svc := newMinimalService("http://localhost:1")
	desc := domain.ResourceDescriptor{
		Group:           "example.grafana.app",
		FallbackVersion: "v1beta1",
		ResourceName:    "things",
		Kind:            "Thing",
	}

	result := svc.ResolveAPIVersion(desc, "example.grafana.app/v1beta1")
	require.Equal(t, "v1beta1", result)
}

func TestDiscoverAPIGroup_AlphaWarning(t *testing.T) {
	const group = "example.grafana.app"
	srv := discoveryServer(t, group, "v1alpha1", []string{"v1alpha1"})

	handler := &capturingHandler{}
	orig := slog.Default()
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() { slog.SetDefault(orig) })

	svc := newMinimalService(srv.URL)
	info, err := svc.DiscoverAPIGroup(group)
	require.NoError(t, err)
	require.Equal(t, "v1alpha1", info.PreferredVersion)
	assert.True(t, handler.hasWarnContaining("alpha"), "expected alpha stability warning on discovery")
}

func TestDiscoverAPIGroup_NoAlphaWarningForStable(t *testing.T) {
	const group = "example.grafana.app"
	srv := discoveryServer(t, group, "v1beta1", []string{"v1beta1"})

	handler := &capturingHandler{}
	orig := slog.Default()
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() { slog.SetDefault(orig) })

	svc := newMinimalService(srv.URL)
	info, err := svc.DiscoverAPIGroup(group)
	require.NoError(t, err)
	require.Equal(t, "v1beta1", info.PreferredVersion)
	assert.False(t, handler.hasWarnContaining("alpha"), "expected no alpha warning for a beta version")
}
