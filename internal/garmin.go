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
		if existing, ok := existingActivitiesMap[providerActivityID]; ok && existing.ActivityEnduranceID.Valid {
			continue
		}

		if err := h.storeGarminActivity(ctx, client, prov, task.AthleteID, summary); err != nil {
			if errors.Is(err, stride.ErrRateLimitExceeded) {
				return err
			}

			failed++
			slog.Error("Failed to process Garmin activity", "athleteId", task.AthleteID, "activityId", summary.ActivityID, "error", err)

			continue
		}

		processed++
	}

	if bar != nil {
		_ = bar.Finish()
	}

	slog.Info("Successfully processed Garmin historical activities", "athleteId", task.AthleteID, "processedCount", processed, "failedCount", failed)

	return nil
}

func (h *Handler) storeGarminActivity(ctx context.Context, client *garmin.Client, prov *provider.Provider, athleteID uuid.UUID, summary garmin.ActivitySummary) error {
	detailedActivity, err := client.GetActivity(ctx, summary.ActivityID)
	if err != nil {
		return fmt.Errorf("failed to get Garmin activity %d: %w", summary.ActivityID, err)
	}

	data, err := json.Marshal(detailedActivity)
	if err != nil {
		return fmt.Errorf("failed to marshal Garmin activity: %w", err)
	}

	activityRaw := activity.ProviderActivityRawData{
		ProviderID:         prov.ID,
		AthleteID:          athleteID,
		ProviderActivityID: strconv.FormatInt(summary.ActivityID, 10),
		StartTime:          summary.StartTimeGMT.Time(),
		ElapsedTime:        int(summary.ElapsedDuration),
		Data:               data,
	}

	if offset, ok := garminUTCOffset(summary); ok {
		activityRaw.UTCOffset = sql.NullInt32{Int32: offset, Valid: true}
	}

	activityRawID, err := h.store.SaveProviderActivityRawData(ctx, &activityRaw)
	if err != nil {
		return fmt.Errorf("failed to save Garmin activity: %w", err)
	}
	activityRaw.ID = activityRawID

	timeseries := garminActivityTimeseries{}

	filename, fileData, err := client.GetActivityFile(ctx, summary.ActivityID)
	if err != nil {
		if errors.Is(err, stride.ErrRateLimitExceeded) {
			return err
		}

		var httpErr *garmin.HTTPError
		if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusNotFound {
			return fmt.Errorf("failed to download Garmin activity file: %w", err)
		}

		slog.Warn("Garmin activity has no downloadable file", "activityId", summary.ActivityID)
	} else {
		uri, err := h.store.UploadActivityFile(ctx, stride.ProviderGarmin, activityRawID, filepath.Base(filename), fileData)
		if err != nil {
			return fmt.Errorf("failed to upload Garmin activity file: %w", err)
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
				return err
			}

			timeseries.ActivityTimeseries = *parsed
		}
	}

	err = h.store.UploadRawActivityDetails(ctx, stride.ProviderGarmin, &activityRaw, timeseries)
	if err != nil {
		return fmt.Errorf("failed to upload raw activity details: %w", err)
	}

	act, err := h.store.StoreActivityEndurance(ctx, stride.ProviderGarmin, &activityRaw, detailedActivity, timeseries)
	if err != nil {
		return err
	}

	if act != nil && len(act.Tags) > 0 {
		err = h.store.UpsertTagsAndLinkActivity(ctx, act, act.Tags)
		if err != nil {
			return err
		}
	}

	return nil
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
