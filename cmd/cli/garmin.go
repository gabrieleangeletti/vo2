package main

import (
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/schollz/progressbar/v3"
	"github.com/spf13/cobra"

	"github.com/gabrieleangeletti/vo2/internal"
	"github.com/gabrieleangeletti/vo2/provider"
)

func newGarminCmd(cfg *config) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "garmin",
		Short: "Garmin cli",
		Long:  `Garmin cli`,
	}

	cmd.AddCommand(garminLinkCmd(cfg))
	cmd.AddCommand(garminSyncCmd(cfg))

	return cmd
}

func garminLinkCmd(cfg *config) *cobra.Command {
	return &cobra.Command{
		Use:   "link <athleteID>",
		Short: "Link the Garmin account to an athlete",
		Long:  `Link the Garmin account to an athlete`,
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			athleteID, err := uuid.Parse(args[0])
			if err != nil {
				log.Fatal(err)
			}

			ctx := cmd.Context()

			prov, err := provider.GetBySlug(cfg.DB, "garmin")
			if err != nil {
				log.Fatal(err)
			}

			tx, err := cfg.DB.Beginx()
			if err != nil {
				log.Fatal(err)
			}
			defer tx.Rollback()

			account, err := internal.UpsertAthleteProviderAccount(ctx, tx, athleteID, prov.ID, "")
			if err != nil {
				log.Fatal(err)
			}

			if err := tx.Commit(); err != nil {
				log.Fatal(err)
			}

			fmt.Printf("Linked Garmin to athlete %s\n", account.AthleteID)
		},
	}
}

func garminSyncCmd(cfg *config) *cobra.Command {
	var athleteID string
	var startDate string
	var endDate string

	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Pull Garmin activities",
		Long:  `Pull Garmin activities`,
		Run: func(cmd *cobra.Command, args []string) {
			athlete, err := uuid.Parse(athleteID)
			if err != nil {
				log.Fatal(err)
			}

			start, err := time.Parse("2006-01-02", startDate)
			if err != nil {
				log.Fatal(err)
			}

			end, err := time.Parse("2006-01-02", endDate)
			if err != nil {
				log.Fatal(err)
			}
			end = end.AddDate(0, 0, 1)

			prov, err := provider.GetBySlug(cfg.DB, "garmin")
			if err != nil {
				log.Fatal(err)
			}

			ctx := cmd.Context()
			handler := internal.NewHandler(cfg.DB)

			progress := func(total int) *progressbar.ProgressBar {
				return progressbar.Default(int64(total))
			}

			for monthStart := firstOfMonth(start); monthStart.Before(end); monthStart = monthStart.AddDate(0, 1, 0) {
				monthEnd := monthStart.AddDate(0, 1, 0)
				if monthEnd.After(end) {
					monthEnd = end
				}

				task := internal.HistoricalDataTask{
					AthleteID:  athlete,
					ProviderID: prov.ID,
					Type:       internal.HistoricalDataTaskTypeActivity,
					StartTime:  monthStart,
					EndTime:    monthEnd,
				}

				if err := handler.ProcessGarminHistoricalDataTask(ctx, task, progress); err != nil {
					log.Fatal(err)
				}
			}
		},
	}

	cmd.Flags().StringVar(&athleteID, "athlete", "", "Athlete ID")
	cmd.Flags().StringVar(&startDate, "start", time.Now().AddDate(0, -2, 0).Format("2006-01-02"), "Start date (YYYY-MM-DD)")
	cmd.Flags().StringVar(&endDate, "end", time.Now().Format("2006-01-02"), "End date (YYYY-MM-DD)")
	_ = cmd.MarkFlagRequired("athlete")

	return cmd
}

func firstOfMonth(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
