package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/esnet/gdg/internal/adapter/grafana/core"
	configDomain "github.com/esnet/gdg/internal/config/config_domain"
	"github.com/esnet/gdg/internal/domain"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestDashNGo(t *testing.T, serverURL string, token string) *DashNGoImpl {
	t.Helper()

	grafanaConf := &configDomain.GrafanaConfig{
		URL: serverURL,
	}
	if token != "" {
		grafanaConf.Apply(configDomain.WithSecureAuth(configDomain.SecureModel{Token: token}))
	}

	gdgConfig := &configDomain.GDGAppConfiguration{
		ViperConfig: viper.New(),
		ContextName: "test",
		Contexts: map[string]*configDomain.GrafanaConfig{
			"test": grafanaConf,
		},
		Global: &configDomain.AppGlobals{RetryCount: 1, RetryDelay: "5ms"},
	}

	impl := &DashNGoImpl{
		Service: core.Service{
			GdgConfig:   gdgConfig,
			GrafanaConf: grafanaConf,
		},
	}
	impl.InitDiscoveryCache()
	return impl
}

// orgHandler stands up a fake /api/org endpoint reporting the given org.
func orgHandler(t *testing.T, id int64, name string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "name": name})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

// TestInitOrganizations_TokenAuth_NoConfiguredName_ResolvesFromToken verifies
// that when a token is configured with no organization_name set, GDG queries
// the token's own /api/org identity and caches the real org name, instead of
// leaving GetOrganizationName() at "unknown" for the rest of the run.
func TestInitOrganizations_TokenAuth_NoConfiguredName_ResolvesFromToken(t *testing.T) {
	server := orgHandler(t, 1, "Main Org.")

	svc := newTestDashNGo(t, server.URL, "glsa_faketoken")
	assert.Equal(t, "unknown", svc.GrafanaConf.GetOrganizationName(), "sanity: unresolved token context starts at unknown")

	svc.InitOrganizations()

	assert.Equal(t, "Main Org.", svc.GrafanaConf.GetOrganizationName())
}

// TestInitOrganizations_TokenAuth_ConfiguredNameMatches_NoOverride verifies
// that when organization_name already matches the token's real org, it's
// left exactly as configured (and, incidentally, actually gets checked now).
func TestInitOrganizations_TokenAuth_ConfiguredNameMatches_NoOverride(t *testing.T) {
	server := orgHandler(t, 1, "Main Org.")

	svc := newTestDashNGo(t, server.URL, "glsa_faketoken")
	svc.GrafanaConf.OrganizationName = "Main Org."

	svc.InitOrganizations()

	assert.Equal(t, "Main Org.", svc.GrafanaConf.GetOrganizationName())
}

// TestInitOrganizations_TokenAuth_ConfiguredNameMismatch_OverridesToActual
// verifies the reliability fix: previously a token with an explicitly
// configured organization_name that didn't match its real org was never
// checked against reality -- it just got a generic warning and kept running
// under the wrong name for the rest of the session (which feeds real
// on-disk backup/restore paths). Now the live identity wins.
func TestInitOrganizations_TokenAuth_ConfiguredNameMismatch_OverridesToActual(t *testing.T) {
	server := orgHandler(t, 2, "Second Org")

	svc := newTestDashNGo(t, server.URL, "glsa_faketoken")
	svc.GrafanaConf.OrganizationName = "Configured Org"

	svc.InitOrganizations()

	assert.Equal(t, "Second Org", svc.GrafanaConf.GetOrganizationName(), "the token's actual org must win over a stale/incorrect configured name")
}

// TestInitOrganizations_Anonymous_NoConfiguredName_ResolvesFromCurrentOrg
// verifies that anonymous access (no token, no basic auth) gets the same
// resolution as token auth -- the gap that let an anonymous context stay
// stuck reporting "unknown" forever, since the old code only checked
// GetAPIToken() != "" and anonymous access has none.
func TestInitOrganizations_Anonymous_NoConfiguredName_ResolvesFromCurrentOrg(t *testing.T) {
	server := orgHandler(t, 2, "Public")

	svc := newTestDashNGo(t, server.URL, "")
	assert.Equal(t, "unknown", svc.GrafanaConf.GetOrganizationName(), "sanity: unresolved anonymous context starts at unknown")

	svc.InitOrganizations()

	assert.Equal(t, "Public", svc.GrafanaConf.GetOrganizationName())
}

// TestInitOrganizations_CipherToken_DecryptedBeforeOrgResolution verifies the
// full Login → InitOrganizations sequence for a cipher-encrypted token: the
// token must be decrypted by Login() before InitOrganizations() calls /api/org,
// so the authenticated org (ESnet) is returned rather than the anonymous org
// (Public) that an unauthenticated request would reach.
//
// Regression test: the branch build was sending the raw encrypted token (or no
// token) to /api/org, causing Grafana to treat the request as anonymous and
// return the wrong org, overwriting the configured organization_name.
func TestInitOrganizations_CipherToken_DecryptedBeforeOrgResolution(t *testing.T) {
	const rawEncryptedToken = "encrypted-token"
	const decryptedToken = "glsa_real_token"
	const expectedOrg = "ESnet"

	// Record the Authorization header that /api/org actually receives so we can
	// assert the decrypted token was used, not the raw encrypted value.
	var receivedAuth string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		receivedAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		if receivedAuth == "Bearer "+decryptedToken {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "name": expectedOrg})
		} else {
			// Unauthenticated or wrong token — simulate anonymous org.
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 2, "name": "Public"})
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	svc := newTestDashNGo(t, server.URL, "")
	svc.GrafanaConf.OrganizationName = expectedOrg

	// Mark the cipher plugin as enabled so Login() calls UpdateSecureModel.
	svc.GdgConfig.PluginConfig.CipherPlugin = &configDomain.CipherConfig{Disabled: false}

	// Inject the encrypted token and a fake cipher encoder.
	require.NoError(t, svc.GrafanaConf.TestSetSecureAuth(configDomain.SecureModel{
		Token: rawEncryptedToken,
	}))
	svc.Encoder = &fakeDecryptingEncoder{
		decryptMap: map[string]string{rawEncryptedToken: decryptedToken},
	}
	svc.LookupSvc = &noOpLookupSvc{}

	// Production sequence: Login() decrypts, InitOrganizations() calls /api/org.
	svc.Login()
	svc.InitOrganizations()

	assert.Equal(t, "Bearer "+decryptedToken, receivedAuth,
		"/api/org must receive the decrypted Bearer token, not the raw encrypted value")
	assert.Equal(t, expectedOrg, svc.GrafanaConf.GetOrganizationName(),
		"the authenticated org must be preserved, not overwritten by the anonymous org")
}

// fakeDecryptingEncoder simulates a cipher encoder that decrypts tokens using a
// fixed map. Only DecodeValue is exercised by Login(); the other methods are
// identity no-ops for this test.
type fakeDecryptingEncoder struct {
	decryptMap map[string]string
}

func (f *fakeDecryptingEncoder) DecodeValue(in string) (string, error) {
	if v, ok := f.decryptMap[in]; ok {
		return v, nil
	}
	return in, nil
}

func (f *fakeDecryptingEncoder) EncodeValue(in string) (string, error) { return in, nil }

func (f *fakeDecryptingEncoder) Encode(_ domain.ResourceType, data []byte) ([]byte, error) {
	return data, nil
}

func (f *fakeDecryptingEncoder) Decode(_ domain.ResourceType, data []byte) ([]byte, error) {
	return data, nil
}

// noOpLookupSvc treats every value as a plain (non-lookup) reference — appropriate
// for configs that use only cipher-encrypted tokens with no lookup plugin.
type noOpLookupSvc struct{}

func (n *noOpLookupSvc) IsLookupRef(_ string) bool { return false }
func (n *noOpLookupSvc) Prefix() string            { return "lookup:" }

// TestInitOrganizations_TokenAuth_ApiOrgUnavailable_KeepsConfiguredName
// verifies the fallback when /api/org itself can't be reached: GDG must not
// crash or silently blank out an already-configured name, just warn and
// leave the config as-is. This is also what stops the new always-verify
// behavior from turning a transient network hiccup into a hard crash at
// startup -- resolvePinnedOrgIdentity deliberately avoids
// GetTokenOrganization()/getAssociatedActiveOrg(), which log.Fatal on any
// /api/org error.
func TestInitOrganizations_TokenAuth_ApiOrgUnavailable_KeepsConfiguredName(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/org", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	svc := newTestDashNGo(t, server.URL, "glsa_faketoken")
	svc.GrafanaConf.OrganizationName = "Configured Org"

	svc.InitOrganizations()

	assert.Equal(t, "Configured Org", svc.GrafanaConf.GetOrganizationName(), "an unreachable /api/org must not wipe out an already-configured name")
}
