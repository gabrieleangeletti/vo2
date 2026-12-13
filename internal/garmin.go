package internal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/schollz/progressbar/v3"

	"github.com/gabrieleangeletti/stride"
	"github.com/gabrieleangeletti/stride/garmin"
	"github.com/gabrieleangeletti/vo2/activity"
	"github.com/gabrieleangeletti/vo2/provider"
)

type garminActivityTimeseries struct {
	stride.ActivityTimeseries
}

func (g garminActivityTimeseries) ToTimeseries(startTime time.Time) (*stride.ActivityTimeseries, error) {
	timeseries := g.ActivityTimeseries
	timeseries.StartTime = startTime

	return &timeseries, nil
}

func (h *Handler) ProcessGarminHistoricalDataTask(ctx context.Context, task HistoricalDataTask, progress func(total int) *progressbar.ProgressBar) error {
	prov, err := provider.GetByID(h.db, task.ProviderID)
	if err != nil {
		return fmt.Errorf("failed to get provider: %w", err)
	}

	return h.processGarminHistoricalDataTask(ctx, task, prov, progress)
}

func (h *Handler) processGarminHistoricalDataTask(ctx context.Context, task HistoricalDataTask, prov *provider.Provider, progress func(total int) *progressbar.ProgressBar) error {
	client := NewGarminDriver().NewClient()

	summaries, err := GetGarminActivitySummaries(ctx, client, task.StartTime, task.EndTime)
	if err != nil {
		return fmt.Errorf("failed to get Garmin activities: %w", err)
	}

	existingActivities, err := activity.GetProviderActivityRawData(ctx, h.db, prov.ID, task.AthleteID)
	if err != nil {
		return fmt.Errorf("failed to get existing activities: %w", err)
	}

	existingActivitiesMap := make(map[string]*activity.ProviderActivityRawData, len(existingActivities))
	for _, a := range existingActivities {
		existingActivitiesMap[a.ProviderActivityID] = a
	}

	slog.Info("Processing Garmin historical activities", "athleteId", task.AthleteID, "activityCount", len(summaries), "startTime", task.StartTime, "endTime", task.EndTime)

	var bar *progressbar.ProgressBar
	if progress != nil {
		bar = progress(len(summaries))
	}

	processed := 0
	updated := 0
	failed := 0

	for _, summary := range summaries {
		if bar != nil {
			_ = bar.Add(1)
		}

		if summary.IsParent {
			continue
		}

		isEndurance, err := summary.IsEnduranceActivity()
		if err != nil {
			if errors.Is(err, stride.ErrUnsupportedSportType) {
				continue
			}

			failed++
			slog.Error("Failed to determine Garmin activity type", "athleteId", task.AthleteID, "activityId", summary.ActivityID, "error", err)

			continue
		}

		if !isEndurance {
			continue
		}

		providerActivityID := strconv.FormatInt(summary.ActivityID, 10)
		existing := existingActivitiesMap[providerActivityID]

		detailedActivity, err := client.GetActivity(ctx, summary.ActivityID)
		if err != nil {
			if errors.Is(err, stride.ErrRateLimitExceeded) {
				return err
			}

			failed++
			slog.Error("Failed to get Garmin activity", "athleteId", task.AthleteID, "activityId", summary.ActivityID, "error", err)

			continue
		}

		isUpdate := existing != nil && existing.ActivityEnduranceID.Valid
		if isUpdate {
			changed, err := garminActivityChanged(existing, detailedActivity)
			if err != nil {
				slog.Warn("Failed to compare Garmin activity", "athleteId", task.AthleteID, "activityId", summary.ActivityID, "error", err)
				changed = true
			}

			if !changed {
				continue
			}
		}

		act, err := h.storeGarminActivity(ctx, client, prov, task.AthleteID, summary, existing, detailedActivity)
		if err != nil {
			if errors.Is(err, stride.ErrRateLimitExceeded) {
				return err
			}

			failed++
			slog.Error("Failed to process Garmin activity", "athleteId", task.AthleteID, "activityId", summary.ActivityID, "error", err)

			continue
		}

		if act != nil {
			if err := h.store.UpsertTagsAndLinkActivity(ctx, act, act.Tags); err != nil {
				failed++
				slog.Error("Failed to upsert Garmin activity tags", "athleteId", task.AthleteID, "activityId", summary.ActivityID, "error", err)

				continue
			}

			if isUpdate && act.ProviderID == prov.ID {
				if err := RecomputeActivityThresholdAnalysis(ctx, h.store, task.AthleteID, act); err != nil {
					failed++
					slog.Error("Failed to recompute Garmin activity threshold analysis", "athleteId", task.AthleteID, "activityId", summary.ActivityID, "error", err)

					continue
				}
			}
		}

		if isUpdate {
			updated++
		}
		processed++
	}

	if bar != nil {
		_ = bar.Finish()
	}

	slog.Info("Successfully processed Garmin historical activities", "athleteId", task.AthleteID, "processedCount", processed, "updatedCount", updated, "failedCount", failed)

	return nil
}

func (h *Handler) storeGarminActivity(ctx context.Context, client *garmin.Client, prov *provider.Provider, athleteID uuid.UUID, summary garmin.ActivitySummary, existing *activity.ProviderActivityRawData, detailedActivity *garmin.ActivityDetail) (*activity.EnduranceActivity, error) {
	data, err := json.Marshal(detailedActivity)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal Garmin activity: %w", err)
	}

	activityRaw := activity.ProviderActivityRawData{
		ProviderID:         prov.ID,
		AthleteID:          athleteID,
		ProviderActivityID: strconv.FormatInt(summary.ActivityID, 10),
		StartTime:          summary.StartTimeGMT.Time(),
		ElapsedTime:        int(summary.ElapsedDuration),
		Data:               data,
	}

	if existing != nil {
		activityRaw.IanaTimezone = existing.IanaTimezone
		activityRaw.ActivityEnduranceID = existing.ActivityEnduranceID
		activityRaw.IsPrimary = existing.IsPrimary
	}

	if offset, ok := garminUTCOffset(summary); ok {
		activityRaw.UTCOffset = sql.NullInt32{Int32: offset, Valid: true}
	} else if existing != nil {
		activityRaw.UTCOffset = existing.UTCOffset
	}

	activityRawID, err := h.store.SaveProviderActivityRawData(ctx, &activityRaw)
	if err != nil {
		return nil, fmt.Errorf("failed to save Garmin activity: %w", err)
	}
	activityRaw.ID = activityRawID

	timeseries := garminActivityTimeseries{}

	filename, fileData, err := client.GetActivityFile(ctx, summary.ActivityID)
	if err != nil {
		if errors.Is(err, stride.ErrRateLimitExceeded) {
			return nil, err
		}

		var httpErr *garmin.HTTPError
		if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusNotFound {
			return nil, fmt.Errorf("failed to download Garmin activity file: %w", err)
		}

		slog.Warn("Garmin activity has no downloadable file", "activityId", summary.ActivityID)
	} else {
		uri, err := h.store.UploadActivityFile(ctx, stride.ProviderGarmin, activityRawID, filepath.Base(filename), fileData)
		if err != nil {
			return nil, fmt.Errorf("failed to upload Garmin activity file: %w", err)
		}

		ext := strings.ToLower(filepath.Ext(filename))

		switch ext {
		case ".fit":
			activityRaw.FitFileURI = uri
		case ".gpx":
			activityRaw.GpxFileURI = uri
		default:
			slog.Warn("Unsupported Garmin activity file format", "activityId", summary.ActivityID, "file", filename)
		}

		if ext == ".fit" || ext == ".gpx" {
			parsed, err := parseGarminActivityTimeseries(filename, fileData)
			if err != nil {
				return nil, err
			}

			timeseries.ActivityTimeseries = *parsed
		}
	}

	err = h.store.UploadRawActivityDetails(ctx, stride.ProviderGarmin, &activityRaw, timeseries)
	if err != nil {
		return nil, fmt.Errorf("failed to upload raw activity details: %w", err)
	}

	act, err := h.store.StoreActivityEndurance(ctx, stride.ProviderGarmin, &activityRaw, detailedActivity, timeseries)
	if err != nil {
		return nil, err
	}

	return act, nil
}

func garminActivityChanged(existing *activity.ProviderActivityRawData, detailedActivity *garmin.ActivityDetail) (bool, error) {
	var stored garmin.ActivityDetail
	if err := json.Unmarshal(existing.Data, &stored); err != nil {
		return true, fmt.Errorf("failed to unmarshal stored Garmin activity: %w", err)
	}

	storedLastUpdate, storedHasLastUpdate, err := stored.LastUpdateDate()
	if err != nil {
		return true, fmt.Errorf("failed to get stored Garmin activity last update date: %w", err)
	}

	currentLastUpdate, currentHasLastUpdate, err := detailedActivity.LastUpdateDate()
	if err != nil {
		return true, fmt.Errorf("failed to get Garmin activity last update date: %w", err)
	}

	if currentHasLastUpdate && (!storedHasLastUpdate || !currentLastUpdate.Equal(storedLastUpdate)) {
		return true, nil
	}

	return garminActivityDetailsDiffer(stored, *detailedActivity), nil
}

func garminActivityDetailsDiffer(stored, current garmin.ActivityDetail) bool {
	return stored.ActivityName != current.ActivityName ||
		stored.Description != current.Description ||
		stored.LocationName != current.LocationName ||
		stored.ActivityType.TypeKey != current.ActivityType.TypeKey ||
		!stored.Summary.StartTimeGMT.Time().Equal(current.Summary.StartTimeGMT.Time()) ||
		stored.Summary.Duration != current.Summary.Duration ||
		stored.Summary.MovingDuration != current.Summary.MovingDuration ||
		stored.Summary.ElapsedDuration != current.Summary.ElapsedDuration ||
		stored.Summary.Distance != current.Summary.Distance ||
		stored.Summary.ElevationGain != current.Summary.ElevationGain ||
		stored.Summary.ElevationLoss != current.Summary.ElevationLoss ||
		stored.Summary.AverageSpeed != current.Summary.AverageSpeed ||
		stored.Summary.AverageHR != current.Summary.AverageHR ||
		stored.Summary.MaxHR != current.Summary.MaxHR
}

func parseGarminActivityTimeseries(filename string, data []byte) (*stride.ActivityTimeseries, error) {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".fit":
		return stride.FITFileToActivityTimeseries(data)

	case ".gpx":
		_, timeseries, err := stride.ParseGPXFileFromMemory(data)
		return timeseries, err

	default:
		return nil, fmt.Errorf("unsupported Garmin activity file format: %s", filename)
	}
}

func garminUTCOffset(summary garmin.ActivitySummary) (int32, bool) {
	local := summary.StartTimeLocal.Time()
	gmt := summary.StartTimeGMT.Time()

	if local.IsZero() || gmt.IsZero() {
		return 0, false
	}

	return int32(local.Sub(gmt).Seconds()), true
}
