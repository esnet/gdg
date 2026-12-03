package outbound

import (
	customModels "github.com/esnet/gdg/internal/domain"
	"github.com/grafana/grafana-openapi-client-go/models"
)

type AlertingApi interface {
	AlertContactPoints
	AlertRules
	AlertTemplates
	AlertTimings
	AlertRoutingTrees
}

// AlertingService is the standalone port satisfied by the alerting package's
// ServiceImpl. It covers every alerting operation — contact points, rules,
// templates, mute timings, and routing trees.
type AlertingService interface {
	AlertingApi
}

type AlertRules interface {
	DownloadAlertRules(filter Filter) ([]string, error)
	ListAlertRules(filter Filter) ([]*customModels.AlertRuleWithNestedFolder, error)
	ClearAlertRules(filter Filter) ([]string, error)
	UploadAlertRules(filter Filter) ([]*customModels.AlertRuleWithNestedFolder, error)
}

type AlertContactPoints interface {
	ListContactPoints() ([]*models.ContactPointExport, error)
	DownloadContactPoints() (string, error)
	ClearContactPoints() ([]string, error)
	UploadContactPoints() ([]string, error)
}

type AlertTemplates interface {
	DownloadAlertTemplates(filter Filter) (string, error)
	ListAlertTemplates(filter Filter) ([]*models.NotificationTemplate, error)
	ClearAlertTemplates(filter Filter) ([]string, error)
	UploadAlertTemplates(filter Filter) ([]string, error)
}

// AlertTimings covers the App Platform (K8s-style) TimeInterval API
// (notifications.alerting.grafana.app/v1beta1, resource "timeintervals").
// This supersedes the legacy /api/v1/provisioning/mute-timings endpoint.
//
// Every method accepts a name filter: pass "" to operate on every time
// interval, or a specific metadata.name to scope the operation to just
// that interval.
//
// UploadAlertTimings makes the server fully reflect local storage: it
// creates/updates every matching local interval, then removes any matching
// server-side interval that has no local file.
type AlertTimings interface {
	DownloadAlertTimings(name string) ([]string, error)
	ListAlertTimings(name string) ([]*customModels.TimeIntervalGdg, error)
	ClearAlertTimings(name string) ([]string, error)
	UploadAlertTimings(name string) ([]string, error)
}

// AlertRoutingTrees covers the App Platform (K8s-style) notification routing
// tree API (notifications.alerting.grafana.app/v1beta1, resource
// "routingtrees"). This supports multiple named routing trees per
// namespace/org and exposes the full recursive route structure.
//
// Every method accepts a name filter: pass "" to operate on every routing
// tree, or a specific metadata.name to scope the operation to just that tree.
//
// ClearRoutingTrees deletes each matching tree; when the server rejects the
// delete (the org's protected default tree typically cannot be removed), it
// is reset to domain.DefaultRoutingTreeSpec instead of being skipped.
//
// UploadRoutingTrees makes the server fully reflect local storage: it
// creates/updates every matching local tree, then removes any matching
// server-side tree that has no local file, using the same delete-or-reset
// logic as ClearRoutingTrees for trees the server refuses to delete.
type AlertRoutingTrees interface {
	ListRoutingTrees(name string) ([]*customModels.RoutingTreeGdg, error)
	DownloadRoutingTrees(name string) ([]string, error)
	ClearRoutingTrees(name string) ([]string, error)
	UploadRoutingTrees(name string) ([]string, error)
}
