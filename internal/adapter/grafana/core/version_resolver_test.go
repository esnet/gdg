package core

import (
	"testing"

	configDomain "github.com/esnet/gdg/internal/config/config_domain"
	"github.com/esnet/gdg/internal/domain"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
)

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
