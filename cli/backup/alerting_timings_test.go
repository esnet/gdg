package backup_test

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/esnet/gdg/cli"
	gdgDomain "github.com/esnet/gdg/internal/domain"
	"github.com/esnet/gdg/internal/ports/outbound/mocks"
	"github.com/esnet/gdg/pkg/test_tooling"
	"github.com/stretchr/testify/assert"
)

func timeIntervalGdg(name string, intervalCount int) *gdgDomain.TimeIntervalGdg {
	intervals := make([]any, intervalCount)
	for i := range intervals {
		intervals[i] = map[string]any{"weekdays": []any{fmt.Sprintf("day-%d", i)}}
	}
	return &gdgDomain.TimeIntervalGdg{
		Resource: map[string]any{
			"kind":       "TimeInterval",
			"apiVersion": gdgDomain.GdgTimeIntervalApiVersion,
			// Grafana encodes metadata.name as base64; spec.name is the human-readable display name.
			"metadata": map[string]any{"name": name + "-encoded", "namespace": "default"},
			"spec": map[string]any{
				"name":           name,
				"time_intervals": intervals,
			},
		},
		GdgApiVersion: gdgDomain.GdgTimeIntervalApiVersion,
	}
}

func TestListAlertTimingsCLI(t *testing.T) {
	listCmd := []string{"backup", "alerting", "mute-timings", "list"}
	testCases := []struct {
		skip       bool
		name       string
		validateFn func(t *testing.T, output string)
		setupMocks func(testSvc *mocks.GrafanaService)
	}{
		{
			name: "ErrDataTest",
			validateFn: func(t *testing.T, output string) {
				assert.True(t, strings.Contains(output, "ERR unable to list Orgs mute timings"))
			},
			setupMocks: func(testSvc *mocks.GrafanaService) {
				testSvc.EXPECT().Login().Return()
				testSvc.EXPECT().InitOrganizations().Return()
				testSvc.EXPECT().ListAlertTimings("").Return(nil, fmt.Errorf("boom"))
			},
		},
		{
			name: "NoDataTest",
			validateFn: func(t *testing.T, output string) {
				assert.True(t, strings.Contains(output, "No mute timings found"))
			},
			setupMocks: func(testSvc *mocks.GrafanaService) {
				testSvc.EXPECT().Login().Return()
				testSvc.EXPECT().InitOrganizations().Return()
				testSvc.EXPECT().ListAlertTimings("").Return(nil, nil)
			},
		},
		{
			name: "ListingTest",
			validateFn: func(t *testing.T, output string) {
				assert.True(t, strings.Contains(output, "after-hours"))
				assert.True(t, strings.Contains(output, "weekends"))
			},
			setupMocks: func(testSvc *mocks.GrafanaService) {
				testSvc.EXPECT().Login().Return()
				testSvc.EXPECT().InitOrganizations().Return()
				resp := []*gdgDomain.TimeIntervalGdg{
					timeIntervalGdg("after-hours", 2),
					timeIntervalGdg("weekends", 1),
				}
				testSvc.EXPECT().ListAlertTimings("").Return(resp, nil)
			},
		},
	}
	for _, tc := range testCases {
		if tc.skip {
			slog.Debug("Skipping test", slog.Any("testName", tc.name))
			continue
		}
		slog.Info("Running test", slog.Any("testName", tc.name))
		testSvc := new(mocks.GrafanaService)
		if tc.setupMocks != nil {
			tc.setupMocks(testSvc)
		}
		optionMockSvc := GetOptionMockSvc(testSvc)
		r, w, cleanup := test_tooling.InterceptStdout()
		defer cleanup()

		rootSvc := cli.NewRootService()
		_ = cli.Execute(rootSvc, listCmd, optionMockSvc())
		assert.NoError(t, w.Close())

		out, _ := io.ReadAll(r)
		tc.validateFn(t, string(out))
	}
}

func TestListAlertTimingsCLI_WithNameFilter(t *testing.T) {
	listCmd := []string{"backup", "alerting", "mute-timings", "list", "--name", "after-hours"}
	testSvc := new(mocks.GrafanaService)
	testSvc.EXPECT().Login().Return()
	testSvc.EXPECT().InitOrganizations().Return()
	testSvc.EXPECT().ListAlertTimings("after-hours").Return([]*gdgDomain.TimeIntervalGdg{
		timeIntervalGdg("after-hours", 2),
	}, nil)

	optionMockSvc := GetOptionMockSvc(testSvc)
	r, w, cleanup := test_tooling.InterceptStdout()
	defer cleanup()

	rootSvc := cli.NewRootService()
	err := cli.Execute(rootSvc, listCmd, optionMockSvc())
	assert.Nil(t, err)
	assert.NoError(t, w.Close())

	out, _ := io.ReadAll(r)
	assert.Contains(t, string(out), "after-hours")
}

func TestDownloadAlertTimingsCLI(t *testing.T) {
	downloadCmd := []string{"backup", "alerting", "mute-timings", "download"}
	testCases := []struct {
		name       string
		validateFn func(t *testing.T, output string)
		setupMocks func(testSvc *mocks.GrafanaService)
	}{
		{
			name: "ErrDataTest",
			validateFn: func(t *testing.T, output string) {
				assert.True(t, strings.Contains(output, "ERR unable to download alert timings"))
			},
			setupMocks: func(testSvc *mocks.GrafanaService) {
				testSvc.EXPECT().Login().Return()
				testSvc.EXPECT().InitOrganizations().Return()
				testSvc.EXPECT().DownloadAlertTimings("").Return(nil, fmt.Errorf("boom"))
			},
		},
		{
			name: "SuccessDownload",
			validateFn: func(t *testing.T, output string) {
				assert.True(t, strings.Contains(output, "after-hours.json"))
			},
			setupMocks: func(testSvc *mocks.GrafanaService) {
				testSvc.EXPECT().Login().Return()
				testSvc.EXPECT().InitOrganizations().Return()
				testSvc.EXPECT().DownloadAlertTimings("").Return([]string{"alerting-time-intervals/after-hours.json"}, nil)
			},
		},
	}
	for _, tc := range testCases {
		slog.Info("Running test", slog.Any("testName", tc.name))
		testSvc := new(mocks.GrafanaService)
		if tc.setupMocks != nil {
			tc.setupMocks(testSvc)
		}
		optionMockSvc := GetOptionMockSvc(testSvc)
		r, w, cleanup := test_tooling.InterceptStdout()
		defer cleanup()

		rootSvc := cli.NewRootService()
		_ = cli.Execute(rootSvc, downloadCmd, optionMockSvc())
		assert.NoError(t, w.Close())

		out, _ := io.ReadAll(r)
		tc.validateFn(t, string(out))
	}
}

func TestDownloadAlertTimingsCLI_WithNameFilter(t *testing.T) {
	downloadCmd := []string{"backup", "alerting", "mute-timings", "download", "--name", "after-hours"}
	testSvc := new(mocks.GrafanaService)
	testSvc.EXPECT().Login().Return()
	testSvc.EXPECT().InitOrganizations().Return()
	testSvc.EXPECT().DownloadAlertTimings("after-hours").Return([]string{"alerting-time-intervals/after-hours.json"}, nil)

	optionMockSvc := GetOptionMockSvc(testSvc)
	r, w, cleanup := test_tooling.InterceptStdout()
	defer cleanup()

	rootSvc := cli.NewRootService()
	err := cli.Execute(rootSvc, downloadCmd, optionMockSvc())
	assert.Nil(t, err)
	assert.NoError(t, w.Close())

	out, _ := io.ReadAll(r)
	assert.Contains(t, string(out), "after-hours.json")
}

func TestClearAlertTimingsCLI(t *testing.T) {
	clearCmd := []string{"backup", "alerting", "mute-timings", "clear"}
	testCases := []struct {
		name       string
		validateFn func(t *testing.T, output string)
		setupMocks func(testSvc *mocks.GrafanaService)
	}{
		{
			name: "ErrDataTest",
			validateFn: func(t *testing.T, output string) {
				assert.True(t, strings.Contains(output, "ERR unable to delete Orgs alerts timings"))
			},
			setupMocks: func(testSvc *mocks.GrafanaService) {
				testSvc.EXPECT().Login().Return()
				testSvc.EXPECT().InitOrganizations().Return()
				testSvc.EXPECT().ClearAlertTimings("").Return(nil, fmt.Errorf("boom"))
			},
		},
		{
			name: "NoDataTest",
			validateFn: func(t *testing.T, output string) {
				assert.True(t, strings.Contains(output, "No mute timings found"))
			},
			setupMocks: func(testSvc *mocks.GrafanaService) {
				testSvc.EXPECT().Login().Return()
				testSvc.EXPECT().InitOrganizations().Return()
				testSvc.EXPECT().ClearAlertTimings("").Return(nil, nil)
			},
		},
		{
			name: "SuccessClear",
			validateFn: func(t *testing.T, output string) {
				assert.True(t, strings.Contains(output, "after-hours"))
			},
			setupMocks: func(testSvc *mocks.GrafanaService) {
				testSvc.EXPECT().Login().Return()
				testSvc.EXPECT().InitOrganizations().Return()
				testSvc.EXPECT().ClearAlertTimings("").Return([]string{"after-hours"}, nil)
			},
		},
	}
	for _, tc := range testCases {
		slog.Info("Running test", slog.Any("testName", tc.name))
		testSvc := new(mocks.GrafanaService)
		if tc.setupMocks != nil {
			tc.setupMocks(testSvc)
		}
		optionMockSvc := GetOptionMockSvc(testSvc)
		r, w, cleanup := test_tooling.InterceptStdout()
		defer cleanup()

		rootSvc := cli.NewRootService()
		_ = cli.Execute(rootSvc, clearCmd, optionMockSvc())
		assert.NoError(t, w.Close())

		out, _ := io.ReadAll(r)
		tc.validateFn(t, string(out))
	}
}

func TestClearAlertTimingsCLI_WithNameFilter(t *testing.T) {
	clearCmd := []string{"backup", "alerting", "mute-timings", "clear", "--name", "after-hours"}
	testSvc := new(mocks.GrafanaService)
	testSvc.EXPECT().Login().Return()
	testSvc.EXPECT().InitOrganizations().Return()
	testSvc.EXPECT().ClearAlertTimings("after-hours").Return([]string{"after-hours"}, nil)

	optionMockSvc := GetOptionMockSvc(testSvc)
	r, w, cleanup := test_tooling.InterceptStdout()
	defer cleanup()

	rootSvc := cli.NewRootService()
	err := cli.Execute(rootSvc, clearCmd, optionMockSvc())
	assert.Nil(t, err)
	assert.NoError(t, w.Close())

	out, _ := io.ReadAll(r)
	assert.Contains(t, string(out), "after-hours")
}

func TestUploadAlertTimingsCLI(t *testing.T) {
	uploadCmd := []string{"backup", "alerting", "mute-timings", "upload"}
	testCases := []struct {
		name       string
		validateFn func(t *testing.T, output string)
		setupMocks func(testSvc *mocks.GrafanaService)
	}{
		{
			name: "ErrDataTest",
			validateFn: func(t *testing.T, output string) {
				assert.True(t, strings.Contains(output, "ERR unable to upload Orgs alerts timings"))
			},
			setupMocks: func(testSvc *mocks.GrafanaService) {
				testSvc.EXPECT().Login().Return()
				testSvc.EXPECT().InitOrganizations().Return()
				testSvc.EXPECT().UploadAlertTimings("").Return(nil, fmt.Errorf("boom"))
			},
		},
		{
			name: "NoDataTest",
			validateFn: func(t *testing.T, output string) {
				assert.True(t, strings.Contains(output, "No mute timings found") || !strings.Contains(output, "after-hours"))
			},
			setupMocks: func(testSvc *mocks.GrafanaService) {
				testSvc.EXPECT().Login().Return()
				testSvc.EXPECT().InitOrganizations().Return()
				testSvc.EXPECT().UploadAlertTimings("").Return(nil, nil)
			},
		},
		{
			name: "SuccessUpload",
			validateFn: func(t *testing.T, output string) {
				assert.True(t, strings.Contains(output, "after-hours"))
			},
			setupMocks: func(testSvc *mocks.GrafanaService) {
				testSvc.EXPECT().Login().Return()
				testSvc.EXPECT().InitOrganizations().Return()
				testSvc.EXPECT().UploadAlertTimings("").Return([]string{"after-hours"}, nil)
			},
		},
	}
	for _, tc := range testCases {
		slog.Info("Running test", slog.Any("testName", tc.name))
		testSvc := new(mocks.GrafanaService)
		if tc.setupMocks != nil {
			tc.setupMocks(testSvc)
		}
		optionMockSvc := GetOptionMockSvc(testSvc)

		stdinR, stdinW, _ := os.Pipe()
		origStdin := os.Stdin
		os.Stdin = stdinR
		_, _ = io.WriteString(stdinW, "y\n")
		stdinW.Close()

		r, w, cleanup := test_tooling.InterceptStdout()
		defer cleanup()

		rootSvc := cli.NewRootService()
		_ = cli.Execute(rootSvc, uploadCmd, optionMockSvc())
		assert.NoError(t, w.Close())
		os.Stdin = origStdin

		out, _ := io.ReadAll(r)
		tc.validateFn(t, string(out))
	}
}

func TestUploadAlertTimingsCLI_WithNameFilter(t *testing.T) {
	uploadCmd := []string{"backup", "alerting", "mute-timings", "upload", "--name", "after-hours"}
	testSvc := new(mocks.GrafanaService)
	testSvc.EXPECT().Login().Return()
	testSvc.EXPECT().InitOrganizations().Return()
	testSvc.EXPECT().UploadAlertTimings("after-hours").Return([]string{"after-hours"}, nil)

	optionMockSvc := GetOptionMockSvc(testSvc)

	stdinR, stdinW, _ := os.Pipe()
	origStdin := os.Stdin
	os.Stdin = stdinR
	_, _ = io.WriteString(stdinW, "y\n")
	stdinW.Close()
	defer func() { os.Stdin = origStdin }()

	r, w, cleanup := test_tooling.InterceptStdout()
	defer cleanup()

	rootSvc := cli.NewRootService()
	err := cli.Execute(rootSvc, uploadCmd, optionMockSvc())
	assert.Nil(t, err)
	assert.NoError(t, w.Close())

	out, _ := io.ReadAll(r)
	assert.Contains(t, string(out), "after-hours")
}
