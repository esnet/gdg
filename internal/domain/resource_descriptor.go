package domain

// ResourceDescriptor defines the Kubernetes API coordinates for an App Platform resource type.
type ResourceDescriptor struct {
	Group           string // e.g. "notifications.alerting.grafana.app"
	FallbackVersion string // used when server discovery fails, e.g. "v1beta1"
	ResourceName    string // plural resource name, e.g. "routingtrees"
	Kind            string // e.g. "RoutingTree"
}

// RoutingTreeDescriptor is the ResourceDescriptor for the RoutingTree App Platform resource.
var RoutingTreeDescriptor = ResourceDescriptor{
	Group:           RoutingTreeGroup,
	FallbackVersion: RoutingTreeVersion,
	ResourceName:    RoutingTreeResourceName,
	Kind:            RoutingTreeKind,
}

// TimeIntervalDescriptor is the ResourceDescriptor for the TimeInterval App Platform resource.
var TimeIntervalDescriptor = ResourceDescriptor{
	Group:           TimeIntervalGroup,
	FallbackVersion: TimeIntervalVersion,
	ResourceName:    TimeIntervalResourceName,
	Kind:            TimeIntervalKind,
}

// DashboardDescriptor is the ResourceDescriptor for the Dashboard App Platform resource.
var DashboardDescriptor = ResourceDescriptor{
	Group:           DashboardV2Group,
	FallbackVersion: DashboardV2Version,
	ResourceName:    DashboardV2Resource,
	Kind:            DashboardV2Kind,
}
