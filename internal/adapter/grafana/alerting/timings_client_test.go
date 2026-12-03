package alerting

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/esnet/gdg/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTimeIntervalClient_DiscoversPreferredVersion(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": "Main Org."})
	})
	mux.HandleFunc("/apis", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"groups": []map[string]any{
				{
					"name":             domain.TimeIntervalGroup,
					"preferredVersion": map[string]any{"version": "v2future"},
				},
			},
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	svc := newTestAlertingService(t, server.URL)

	client, ns, apiVersion, err := svc.timeIntervalClient()

	require.NoError(t, err)
	assert.NotNil(t, client)
	assert.Equal(t, "default", ns)
	assert.Equal(t, domain.TimeIntervalGroup+"/v2future", apiVersion)
}

func TestTimeIntervalClient_FallsBackOnDiscoveryFailure(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": "Main Org."})
	})
	mux.HandleFunc("/apis", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	svc := newTestAlertingService(t, server.URL)

	client, ns, apiVersion, err := svc.timeIntervalClient()

	require.NoError(t, err)
	assert.NotNil(t, client)
	assert.Equal(t, "default", ns)
	assert.Equal(t, domain.GdgTimeIntervalApiVersion, apiVersion)
}
