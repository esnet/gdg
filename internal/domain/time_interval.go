package domain

// App Platform (Kubernetes-style) coordinates for the TimeInterval API served
// under /apis. TimeIntervals are the K8s-native successor to the legacy
// /api/v1/provisioning/mute-timings endpoint.
const (
	TimeIntervalGroup        = "notifications.alerting.grafana.app"
	TimeIntervalVersion      = "v1beta1"
	TimeIntervalResourceName = "timeintervals"
	TimeIntervalKind         = "TimeInterval"

	// GdgTimeIntervalApiVersion tags a stored time interval as originating from
	// the App Platform /apis endpoint.
	GdgTimeIntervalApiVersion = TimeIntervalGroup + "/" + TimeIntervalVersion
)

// TimeIntervalGdg is the GDG-internal wrapper around a K8s TimeInterval resource.
// Resource holds the raw unstructured object exactly as returned by the App
// Platform API (metadata, spec with its time_intervals list, etc.), so no
// hand-written schema is required to round-trip it to disk.
// GdgApiVersion records the API version in use at download time.
type TimeIntervalGdg struct {
	Resource      map[string]any `json:"resource"`
	GdgApiVersion string         `json:"gdg_api_version"`
}

// Name returns the human-readable name from spec.name. Grafana's App Platform
// encodes the name as base64 in metadata.name; spec.name is the display name
// that is meaningful to operators and is used for file naming on disk.
func (t *TimeIntervalGdg) Name() string { return t.nestedString("spec", "name") }

// MetadataName returns the K8s metadata.name (base64-encoded by Grafana).
// Used for K8s API operations (Get/Update/Delete) which key on metadata.name.
func (t *TimeIntervalGdg) MetadataName() string { return t.nestedString("metadata", "name") }

func (t *TimeIntervalGdg) Namespace() string { return t.nestedString("metadata", "namespace") }

// IntervalCount returns the number of time interval entries in the spec.
func (t *TimeIntervalGdg) IntervalCount() int {
	if t.Resource == nil {
		return 0
	}
	spec, ok := t.Resource["spec"].(map[string]any)
	if !ok {
		return 0
	}
	intervals, ok := spec["time_intervals"].([]any)
	if !ok {
		return 0
	}
	return len(intervals)
}

func (t *TimeIntervalGdg) nestedString(keys ...string) string {
	if t.Resource == nil {
		return ""
	}
	var current any = t.Resource
	for _, key := range keys {
		m, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current, ok = m[key]
		if !ok {
			return ""
		}
	}
	s, _ := current.(string)
	return s
}
