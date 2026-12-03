package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTimeIntervalGdg_Name_UsesSpecName(t *testing.T) {
	gdg := &TimeIntervalGdg{
		Resource: map[string]any{
			"metadata": map[string]any{"name": "YWZ0ZXItaG91cnM"}, // base64
			"spec":     map[string]any{"name": "after-hours"},
		},
	}
	assert.Equal(t, "after-hours", gdg.Name())
}

func TestTimeIntervalGdg_MetadataName(t *testing.T) {
	gdg := &TimeIntervalGdg{
		Resource: map[string]any{
			"metadata": map[string]any{"name": "YWZ0ZXItaG91cnM"},
			"spec":     map[string]any{"name": "after-hours"},
		},
	}
	assert.Equal(t, "YWZ0ZXItaG91cnM", gdg.MetadataName())
}

func TestTimeIntervalGdg_Name_Missing(t *testing.T) {
	gdg := &TimeIntervalGdg{Resource: map[string]any{}}
	assert.Equal(t, "", gdg.Name())
}

func TestTimeIntervalGdg_Namespace(t *testing.T) {
	gdg := &TimeIntervalGdg{
		Resource: map[string]any{
			"metadata": map[string]any{
				"name":      "after-hours",
				"namespace": "default",
			},
		},
	}
	assert.Equal(t, "default", gdg.Namespace())
}

func TestTimeIntervalGdg_IntervalCount(t *testing.T) {
	gdg := &TimeIntervalGdg{
		Resource: map[string]any{
			"metadata": map[string]any{"name": "after-hours"},
			"spec": map[string]any{
				"time_intervals": []any{
					map[string]any{"weekdays": []any{"monday"}},
					map[string]any{"weekdays": []any{"tuesday"}},
				},
			},
		},
	}
	assert.Equal(t, 2, gdg.IntervalCount())
}

func TestTimeIntervalGdg_IntervalCount_Empty(t *testing.T) {
	gdg := &TimeIntervalGdg{Resource: map[string]any{}}
	assert.Equal(t, 0, gdg.IntervalCount())
}

func TestTimeIntervalConstants(t *testing.T) {
	assert.Equal(t, "notifications.alerting.grafana.app", TimeIntervalGroup)
	assert.Equal(t, "v1beta1", TimeIntervalVersion)
	assert.Equal(t, "timeintervals", TimeIntervalResourceName)
	assert.Equal(t, "TimeInterval", TimeIntervalKind)
	assert.Equal(t, TimeIntervalGroup+"/"+TimeIntervalVersion, GdgTimeIntervalApiVersion)
}

func TestTimeIntervalResource_GetPath(t *testing.T) {
	r := TimeIntervalResource
	path := r.GetPath("output", "Main Org.")
	assert.Equal(t, "output/org_main-org/alerting-time-intervals", path)
}
