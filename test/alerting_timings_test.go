package test

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/esnet/gdg/internal/config"
	gdgDomain "github.com/esnet/gdg/internal/domain"
	"github.com/esnet/gdg/pkg/test_tooling"
	"github.com/esnet/gdg/pkg/test_tooling/common"
	"github.com/esnet/gdg/pkg/test_tooling/path"
	"github.com/stretchr/testify/assert"
)

func TestAlertingTimingsCrud(t *testing.T) {
	assert := assert.New(t)
	assert.NoError(os.Setenv(common.ContextNameEnv, common.TestContextName))
	defer os.Unsetenv(common.ContextNameEnv)

	assert.NoError(path.FixTestDir("test", ".."))
	cfg := config.NewConfig(common.DefaultTestConfig)
	var r *test_tooling.InitContainerResult
	err := Retry(context.Background(), DefaultRetryAttempts, func() error {
		r = test_tooling.InitTest(t, cfg, nil)
		return r.Err
	})
	assert.NoError(err)
	assert.NotNil(r)
	defer func() {
		cleanupErr := r.CleanUp()
		if cleanupErr != nil {
			slog.Warn("Unable to clean up after test", "test", t.Name())
		}
	}()
	apiClient := r.ApiClient

	slog.Info("Uploading Contact Points")
	_, err = apiClient.UploadContactPoints()
	assert.NoError(err)

	timingsList, err := apiClient.ListAlertTimings("")
	assert.NoError(err)
	assert.Equal(0, len(timingsList))

	items, err := apiClient.UploadAlertTimings("")
	assert.NoError(err)
	assert.Equal(1, len(items))

	timingsList, err = apiClient.ListAlertTimings("")
	assert.NoError(err)
	assert.Equal(1, len(timingsList))

	timingItem := timingsList[0]
	assert.Equal("after-hours", timingItem.Name())
	assert.Equal(2, timingItem.IntervalCount())

	_, err = apiClient.DownloadAlertTimings("")
	assert.NoError(err)

	cleared, err := apiClient.ClearAlertTimings("")
	assert.NoError(err)
	assert.Equal(1, len(cleared))

	timingsList, err = apiClient.ListAlertTimings("")
	assert.NoError(err)
	assert.Equal(0, len(timingsList))

	// validate that the downloaded version can be re-uploaded
	_, err = apiClient.UploadAlertTimings("")
	assert.NoError(err)

	timingsList, err = apiClient.ListAlertTimings("")
	assert.NoError(err)
	assert.Equal(1, len(timingsList))

	_ = gdgDomain.TimeIntervalResource // confirm domain type is accessible
}
