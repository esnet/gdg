package resources

import (
	"os"
	"testing"

	configDomain "github.com/esnet/gdg/internal/config/config_domain"
	"github.com/esnet/gdg/internal/domain"
	"github.com/esnet/gdg/pkg/test_tooling/common"
	"github.com/esnet/gdg/pkg/test_tooling/path"
	"github.com/gosimple/slug"
	"github.com/stretchr/testify/assert"
)

func fixEnvironment(t *testing.T) {
	assert.NoError(t, path.FixTestDir("resources", "../../../.."))
	err := os.Setenv(common.ContextNameEnv, "qa")
	assert.Nil(t, err)
}

// Validates the paths for the various entity types using the common
// code used to create folders and generate paths.
func TestSlug(t *testing.T) {
	fixEnvironment(t)
	resourceHelper := NewHelpers()
	defer os.Unsetenv(common.ContextNameEnv)

	result := resourceHelper.GetSlug("thisTestMoo")
	assert.Equal(t, "thistestmoo", result)
	// This
	result = resourceHelper.GetSlug("This Test Moo")
	assert.Equal(t, "this-test-moo", result)
}

func TestUserPath(t *testing.T) {
	fixEnvironment(t)
	resourceHelper := NewHelpers()
	defer os.Unsetenv(common.ContextNameEnv)
	cfg := &configDomain.GrafanaConfig{
		OutputPath: "test/data",
	}
	userPath := resourceHelper.BuildResourceFolder(cfg, "", domain.UserResource, false, false)
	assert.Equal(t, "test/data/users/", userPath)
}

func TestBuildDashboardPath(t *testing.T) {
	fixEnvironment(t)
	resourceHelper := NewHelpers()
	defer os.Unsetenv(common.ContextNameEnv)
	cfg := &configDomain.GrafanaConfig{
		OutputPath:       "test/data",
		OrganizationName: "Your Org",
	}
	result := resourceHelper.BuildResourceFolder(cfg, "General", domain.DashboardResource, false, false)
	assert.Equal(t, "test/data/org_your-org/dashboards/General", result)
}

func TestBuildFolderSourcePath(t *testing.T) {
	fixEnvironment(t)
	resourceHelper := NewHelpers()
	defer os.Unsetenv(common.ContextNameEnv)
	cfg := &configDomain.GrafanaConfig{
		OutputPath:       "test/data",
		OrganizationName: "Your Org",
	}
	result := resourceHelper.BuildResourcePath(cfg, slug.Make("Some Folder"), domain.FolderResource, false, false)
	assert.Equal(t, "test/data/org_your-org/folders/some-folder.json", result)
}

func TestBuildDataSourcePath(t *testing.T) {
	fixEnvironment(t)
	resourceHelper := NewHelpers()
	defer os.Unsetenv(common.ContextNameEnv)
	cfg := &configDomain.GrafanaConfig{
		OutputPath:       "test/data",
		OrganizationName: "Your Org",
	}
	result := resourceHelper.BuildResourcePath(cfg, slug.Make("My DS"), domain.ConnectionResource, false, false)
	assert.Equal(t, "test/data/org_your-org/connections/my-ds.json", result)
}
