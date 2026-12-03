package alerting

import (
	"fmt"

	"github.com/esnet/gdg/internal/domain"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

// timeIntervalClient returns a namespaced dynamic client for TimeInterval
// resources, the resolved namespace, and the resolved API version string. The
// API group version is auto-discovered from the Grafana App Platform;
// domain.TimeIntervalVersion is used when discovery fails.
func (a *serviceImpl) timeIntervalClient() (dynamic.ResourceInterface, string, string, error) {
	cfg, err := a.K8sRestConfig()
	if err != nil {
		return nil, "", "", err
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, "", "", fmt.Errorf("unable to build dynamic client: %w", err)
	}
	version := a.DiscoverAPIGroupVersion(domain.TimeIntervalGroup, domain.TimeIntervalVersion)
	gvr := schema.GroupVersionResource{
		Group:    domain.TimeIntervalGroup,
		Version:  version,
		Resource: domain.TimeIntervalResourceName,
	}
	ns := a.K8sNamespace()
	apiVersion := domain.TimeIntervalGroup + "/" + version
	return dyn.Resource(gvr).Namespace(ns), ns, apiVersion, nil
}
