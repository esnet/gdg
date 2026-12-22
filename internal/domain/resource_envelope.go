package domain

// ResourceEnvelope is the universal GDG on-disk wrapper for App Platform resources.
// T is either a typed struct (e.g. *DashboardResourceV2) or map[string]any
// for unstructured K8s objects. GdgApiVersion is the "group/version" string
// recorded at download time and used to route uploads back to the correct API version.
type ResourceEnvelope[T any] struct {
	Resource      T      `json:"resource"`
	NestedPath    string `json:"nested_path,omitempty"`
	GdgApiVersion string `json:"gdg_api_version"`
}
