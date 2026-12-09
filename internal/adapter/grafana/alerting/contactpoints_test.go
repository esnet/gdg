package alerting

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/esnet/gdg/internal/adapter/storage"
	"github.com/grafana/grafana-openapi-client-go/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// contactPointsExportServer fakes the provisioning export endpoint used by
// ListContactPoints, plus the POST endpoint used by UploadContactPoints when
// creating new receivers.
func contactPointsExportServer(t *testing.T, existing []*models.ContactPointExport) (*httptest.Server, *[]string) {
	t.Helper()
	var created []string

	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": "Main Org."})
	})
	mux.HandleFunc("/api/v1/provisioning/contact-points/export", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"contactPoints": existing})
	})
	mux.HandleFunc("/api/v1/provisioning/contact-points", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body models.EmbeddedContactPoint
		_ = json.NewDecoder(r.Body).Decode(&body)
		created = append(created, body.Name)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(body)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server, &created
}

// TestUploadContactPoints_IndexOutOfBounds is a regression test for the bug where
// the outer loop index (ndx over currentContacts) was incorrectly used to index
// into i.Receivers. When a second contact point (ndx=1) had only one receiver
// (len=1), i.Receivers[1] panicked.
func TestUploadContactPoints_IndexOutOfBounds(t *testing.T) {
	// Two existing contact points in Grafana: the first has two receivers, the
	// second has one. With the old code, ndx=1 and len(second.Receivers)=1
	// caused an index-out-of-bounds panic.
	existing := []*models.ContactPointExport{
		{
			Name: "multi",
			Receivers: []*models.ReceiverExport{
				{UID: "uid-multi-a", Type: "discord"},
				{UID: "uid-multi-b", Type: "slack"},
			},
		},
		{
			Name: "single",
			Receivers: []*models.ReceiverExport{
				{UID: "uid-single-a", Type: "pagerduty"},
			},
		},
	}

	server, created := contactPointsExportServer(t, existing)
	svc := newTestAlertingService(t, server.URL)

	// Write a local contacts.json with one new contact point (unknown UID) so
	// UploadContactPoints exercises the POST (create) path.
	localContacts := []*models.ContactPointExport{
		{
			Name: "new-contact",
			Receivers: []*models.ReceiverExport{
				{UID: "uid-brand-new", Type: "teams", Settings: map[string]any{"url": "https://example.com"}},
			},
		},
	}
	raw, err := json.Marshal(localContacts)
	require.NoError(t, err)

	tmpDir := t.TempDir()
	svc.GrafanaConf.OutputPath = tmpDir
	svc.Storage = storage.NewLocalStorage(t.Context())

	contactsDir := filepath.Join(tmpDir, "org_main-org", "alerting")
	require.NoError(t, os.MkdirAll(contactsDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(contactsDir, "contacts.json"), raw, 0o644))

	// Before the fix this panicked. After the fix it must succeed.
	result, uploadErr := svc.UploadContactPoints()

	require.NoError(t, uploadErr)
	assert.Equal(t, []string{"new-contact"}, result)
	assert.Equal(t, []string{"new-contact"}, *created)
}

// TestUploadContactPoints_UpdatesExistingReceiver verifies that a receiver
// whose UID is already known to Grafana is routed through PUT, not POST.
func TestUploadContactPoints_UpdatesExistingReceiver(t *testing.T) {
	const knownUID = "uid-known"

	existing := []*models.ContactPointExport{
		{Name: "first", Receivers: []*models.ReceiverExport{{UID: "uid-first", Type: "discord"}}},
		{Name: "second", Receivers: []*models.ReceiverExport{{UID: knownUID, Type: "slack"}}},
	}

	var puts []string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": "Main Org."})
	})
	mux.HandleFunc("/api/v1/provisioning/contact-points/export", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"contactPoints": existing})
	})
	mux.HandleFunc("/api/v1/provisioning/contact-points/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body models.EmbeddedContactPoint
		_ = json.NewDecoder(r.Body).Decode(&body)
		puts = append(puts, body.UID)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(body)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	svc := newTestAlertingService(t, server.URL)

	localContacts := []*models.ContactPointExport{
		{Name: "second", Receivers: []*models.ReceiverExport{
			{UID: knownUID, Type: "slack", Settings: map[string]any{"url": "https://hooks.slack.com"}},
		}},
	}
	raw, err := json.Marshal(localContacts)
	require.NoError(t, err)

	tmpDir := t.TempDir()
	svc.GrafanaConf.OutputPath = tmpDir
	svc.Storage = storage.NewLocalStorage(t.Context())

	contactsDir := filepath.Join(tmpDir, "org_main-org", "alerting")
	require.NoError(t, os.MkdirAll(contactsDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(contactsDir, "contacts.json"), raw, 0o644))

	result, uploadErr := svc.UploadContactPoints()

	require.NoError(t, uploadErr)
	assert.Equal(t, []string{"second"}, result)
	assert.Equal(t, []string{knownUID}, puts, "existing receiver must be updated via PUT")
}
