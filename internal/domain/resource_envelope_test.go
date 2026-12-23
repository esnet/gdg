package domain_test

import (
	"encoding/json"
	"testing"

	"github.com/esnet/gdg/internal/domain"
	"github.com/stretchr/testify/require"
)

type simpleResource struct {
	Name  string `json:"name"`
	Value int    `json:"value"`
}

func TestResourceEnvelope_RoundTripUnstructured(t *testing.T) {
	original := domain.ResourceEnvelope[map[string]any]{
		Resource: map[string]any{
			"apiVersion": "notifications.alerting.grafana.app/v1beta1",
			"kind":       "RoutingTree",
			"metadata":   map[string]any{"name": "my-tree"},
		},
		NestedPath:    "some/nested/path",
		GdgApiVersion: "notifications.alerting.grafana.app/v1beta1",
	}

	data, err := json.Marshal(original)
	require.NoError(t, err)

	var decoded domain.ResourceEnvelope[map[string]any]
	require.NoError(t, json.Unmarshal(data, &decoded))

	require.Equal(t, original.GdgApiVersion, decoded.GdgApiVersion)
	require.Equal(t, original.NestedPath, decoded.NestedPath)
	require.Equal(t, original.Resource["kind"], decoded.Resource["kind"])
	require.Equal(t, original.Resource["apiVersion"], decoded.Resource["apiVersion"])
}

func TestResourceEnvelope_GdgApiVersionRoundTrip(t *testing.T) {
	t.Run("non-empty version survives round-trip", func(t *testing.T) {
		env := domain.ResourceEnvelope[map[string]any]{
			Resource:      map[string]any{"key": "val"},
			GdgApiVersion: "dashboard.grafana.app/v2",
		}
		data, err := json.Marshal(env)
		require.NoError(t, err)

		var out domain.ResourceEnvelope[map[string]any]
		require.NoError(t, json.Unmarshal(data, &out))
		require.Equal(t, "dashboard.grafana.app/v2", out.GdgApiVersion)
	})

	t.Run("empty version survives round-trip", func(t *testing.T) {
		env := domain.ResourceEnvelope[map[string]any]{
			Resource:      map[string]any{"key": "val"},
			GdgApiVersion: "",
		}
		data, err := json.Marshal(env)
		require.NoError(t, err)

		var out domain.ResourceEnvelope[map[string]any]
		require.NoError(t, json.Unmarshal(data, &out))
		require.Equal(t, "", out.GdgApiVersion)
	})
}

func TestResourceEnvelope_NestedPathOmitEmpty(t *testing.T) {
	env := domain.ResourceEnvelope[map[string]any]{
		Resource:      map[string]any{},
		GdgApiVersion: "v1",
	}

	data, err := json.Marshal(env)
	require.NoError(t, err)

	// nested_path should not appear in the JSON when empty
	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	_, hasNestedPath := raw["nested_path"]
	require.False(t, hasNestedPath, "nested_path should be omitted when empty")
}

func TestResourceEnvelope_TypedStructResource(t *testing.T) {
	original := domain.ResourceEnvelope[simpleResource]{
		Resource:      simpleResource{Name: "test-resource", Value: 42},
		NestedPath:    "a/b",
		GdgApiVersion: "example.grafana.app/v1",
	}

	data, err := json.Marshal(original)
	require.NoError(t, err)

	var decoded domain.ResourceEnvelope[simpleResource]
	require.NoError(t, json.Unmarshal(data, &decoded))

	require.Equal(t, original.Resource.Name, decoded.Resource.Name)
	require.Equal(t, original.Resource.Value, decoded.Resource.Value)
	require.Equal(t, original.GdgApiVersion, decoded.GdgApiVersion)
	require.Equal(t, original.NestedPath, decoded.NestedPath)
}
