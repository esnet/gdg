package alerting

import (
	"github.com/esnet/gdg/internal/domain"
	"k8s.io/client-go/dynamic"
)

// timeIntervalClient returns a namespaced dynamic client for TimeInterval
// resources using the server's preferred API version (auto-discovered). Used
// for read operations (List, Download, Clear) where the manifest version is
// not relevant.
func (a *serviceImpl) timeIntervalClient() (dynamic.ResourceInterface, string, string, error) {
	return a.K8sResourceClient(domain.TimeIntervalDescriptor)
}
