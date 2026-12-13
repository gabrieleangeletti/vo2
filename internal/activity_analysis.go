package internal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/gabrieleangeletti/stride"
	"github.com/gabrieleangeletti/vo2/activity"
	"github.com/gabrieleangeletti/vo2/store"
)

func RecomputeActivityThresholdAnalysis(ctx context.Context, st store.Store, athleteID uuid.UUID, act *activity.EnduranceActivity) error {
	if err := st.DeleteActivityThresholdAnalysis(ctx, act.ID); err != nil {
		return fmt.Errorf("failed to delete activity threshold analysis: %w", err)
	}

	measurements, err := st.GetAthleteCurrentMeasurements(ctx, athleteID)
	if err != nil {
		return fmt.Errorf("failed to get athlete measurements: %w", err)
	}

	timeseries, err := st.GetActivityTimeseries(ctx, act)
	if err != nil {
		if errors.Is(err, activity.ErrNoGPXFile) || errors.Is(err, stride.ErrNoTrackPoints) {
			_, err = st.UpsertActivityThresholdAnalysis(ctx, &activity.ThresholdAnalysis{
				ActivityEnduranceID: act.ID,
				TimeAtLt1Threshold:  0,
				TimeAtLt2Threshold:  0,
				RawAnalysis:         []byte("{}"),
			})
			return err
		}

		return fmt.Errorf("failed to get activity timeseries: %w", err)
	}

	result, err := stride.AnalyzeHeartRateThresholds(timeseries, stride.HRThresholdAnalysisConfig{
		LT1:                        uint8(measurements.Lt1Value),
		LT2:                        uint8(measurements.Lt2Value),
		BucketSizeSeconds:          40,
		MinValidPointsPerBucket:    5,
		ThresholdTolerancePercent:  0.05,
		LT1OverlapTolerancePercent: 0.05,
		MinConsecutiveBuckets:      6,
		ConsecutivePeriodThreshold: 0.80,
	})
	if err != nil {
		return fmt.Errorf("failed to analyze activity thresholds: %w", err)
	}

	rawAnalysis, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("failed to marshal activity threshold analysis: %w", err)
	}

	_, err = st.UpsertActivityThresholdAnalysis(ctx, &activity.ThresholdAnalysis{
		ActivityEnduranceID: act.ID,
		TimeAtLt1Threshold:  int32(result.TimeAtLT1Seconds),
		TimeAtLt2Threshold:  int32(result.TimeAtLT2Seconds),
		RawAnalysis:         rawAnalysis,
	})
	if err != nil {
		return fmt.Errorf("failed to upsert activity threshold analysis: %w", err)
	}

	return nil
}
