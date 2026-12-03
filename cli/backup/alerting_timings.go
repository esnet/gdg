package backup

import (
	"context"
	"log/slog"
	"os"

	"github.com/bep/simplecobra"
	"github.com/esnet/gdg/cli/domain"
	gdgDomain "github.com/esnet/gdg/internal/domain"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

func newAlertingTimingsCommand() simplecobra.Commander {
	description := "Manage Alerting Mute Timings"
	return &domain.SimpleCommand{
		NameP: "mute-timings",
		Short: description,
		Long:  description,
		WithCFunc: func(cmd *cobra.Command, r *domain.RootCommand) {
			cmd.Aliases = []string{"timings", "mute-timing", "timing", "t"}
		},
		CommandsList: []simplecobra.Commander{
			newListTimingsCmd(),
			newDownloadTimingsCmd(),
			newUploadTimingsCmd(),
			newClearTimingsCmd(),
		},
		RunFunc: func(ctx context.Context, cd *simplecobra.Commandeer, rootCmd *domain.RootCommand, args []string) error {
			return cd.CobraCommand.Help()
		},
	}
}

func newListTimingsCmd() simplecobra.Commander {
	description := "List all alert timings for the given Organization"
	return &domain.SimpleCommand{
		NameP: "list",
		Short: description,
		Long:  description,
		WithCFunc: func(cmd *cobra.Command, r *domain.RootCommand) {
			cmd.Aliases = []string{"l"}
			cmd.Flags().String("name", "", "filter by time interval name")
		},
		RunFunc: func(ctx context.Context, cd *simplecobra.Commandeer, rootCmd *domain.RootCommand, args []string) error {
			name, _ := cd.CobraCommand.Flags().GetString("name")
			slog.Info("Listing all alert timings",
				slog.String("Organization", GetOrganizationName(rootCmd.ConfigSvc())),
				slog.String("context", rootCmd.ConfigSvc().GetContext()))

			timingsList, err := rootCmd.GrafanaSvc().ListAlertTimings(name)
			if err != nil {
				slog.Error("unable to list Orgs mute timings", slog.Any("err", err))
				return nil
			}
			if len(timingsList) == 0 {
				slog.Info("No mute timings found")
			} else {
				printAlertTimings(timingsList)
			}
			return nil
		},
	}
}

// getTimingsTableWriter creates a table.Writer configured for outputting timing summaries.
func getTimingsTableWriter() table.Writer {
	writer := table.NewWriter()
	writer.SetOutputMirror(os.Stdout)
	writer.SetStyle(table.StyleLight)
	writer.AppendHeader(table.Row{"name", "interval count"}, table.RowConfig{AutoMerge: true})
	return writer
}

// printAlertTimings prints a summary table of time interval resources.
func printAlertTimings(intervals []*gdgDomain.TimeIntervalGdg) {
	writer := getTimingsTableWriter()
	for _, interval := range intervals {
		writer.AppendRow(table.Row{interval.Name(), interval.IntervalCount()})
	}
	writer.Render()
}

func newDownloadTimingsCmd() simplecobra.Commander {
	description := "Download all alert timings for the given Organization"
	return &domain.SimpleCommand{
		NameP: "download",
		Short: description,
		Long:  description,
		WithCFunc: func(cmd *cobra.Command, r *domain.RootCommand) {
			cmd.Aliases = []string{"d"}
			cmd.Flags().String("name", "", "filter by time interval name")
		},
		RunFunc: func(ctx context.Context, cd *simplecobra.Commandeer, rootCmd *domain.RootCommand, args []string) error {
			name, _ := cd.CobraCommand.Flags().GetString("name")
			slog.Info("Download all alert timings",
				slog.String("Organization", GetOrganizationName(rootCmd.ConfigSvc())),
				slog.String("context", rootCmd.ConfigSvc().GetContext()))

			files, err := rootCmd.GrafanaSvc().DownloadAlertTimings(name)
			if err != nil {
				slog.Error("unable to download alert timings", "err", err)
			} else {
				for _, f := range files {
					slog.Info("alert timing successfully downloaded", slog.Any("file", f))
				}
			}
			return nil
		},
	}
}

func newUploadTimingsCmd() simplecobra.Commander {
	description := "Upload all alert timings for the given Organization"
	return &domain.SimpleCommand{
		NameP: "upload",
		Short: description,
		Long:  description,
		WithCFunc: func(cmd *cobra.Command, r *domain.RootCommand) {
			cmd.Aliases = []string{"u"}
			cmd.Flags().String("name", "", "filter by time interval name")
		},
		RunFunc: func(ctx context.Context, cd *simplecobra.Commandeer, rootCmd *domain.RootCommand, args []string) error {
			name, _ := cd.CobraCommand.Flags().GetString("name")
			rootCmd.TableObj.AppendHeader(table.Row{"name"})
			slog.Info("Uploading all alert timings for context",
				slog.String("Organization", GetOrganizationName(rootCmd.ConfigSvc())),
				slog.String("context", rootCmd.ConfigSvc().GetContext()))

			files, err := rootCmd.GrafanaSvc().UploadAlertTimings(name)
			if err != nil {
				slog.Error("unable to upload Orgs alerts timings", slog.Any("err", err))
				return nil
			}
			for _, link := range files {
				rootCmd.TableObj.AppendRow(table.Row{link})
			}
			rootCmd.Render(cd.CobraCommand, files)
			return nil
		},
	}
}

func newClearTimingsCmd() simplecobra.Commander {
	description := "Delete all alert timings for the given Organization"
	return &domain.SimpleCommand{
		NameP: "clear",
		Short: description,
		Long:  description,
		WithCFunc: func(cmd *cobra.Command, r *domain.RootCommand) {
			cmd.Aliases = []string{"c"}
			cmd.Flags().String("name", "", "filter by time interval name")
		},
		RunFunc: func(ctx context.Context, cd *simplecobra.Commandeer, rootCmd *domain.RootCommand, args []string) error {
			name, _ := cd.CobraCommand.Flags().GetString("name")
			slog.Info("Delete all alert timings")
			cleared, err := rootCmd.GrafanaSvc().ClearAlertTimings(name)
			if err != nil {
				slog.Error("unable to delete Orgs alerts timings", slog.Any("err", err))
				return nil
			}
			if len(cleared) == 0 {
				slog.Info("No mute timings found")
			} else {
				for _, c := range cleared {
					slog.Info("alert timing successfully cleared", "name", c)
				}
			}
			return nil
		},
	}
}
