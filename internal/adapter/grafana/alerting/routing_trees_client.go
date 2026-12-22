package alerting

import (
	"github.com/esnet/gdg/internal/domain"
	"k8s.io/client-go/dynamic"
)

// routingTreeClient returns a namespaced dynamic client for RoutingTree resources
// using the server's preferred API version (auto-discovered). Used for read
// operations (List, Download, Clear) where the manifest version is not relevant.
func (a *serviceImpl) routingTreeClient() (dynamic.ResourceInterface, string, string, error) {
	return a.K8sResourceClient(domain.RoutingTreeDescriptor)
}
