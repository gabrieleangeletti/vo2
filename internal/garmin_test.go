package internal

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/gabrieleangeletti/stride/garmin"
	"github.com/gabrieleangeletti/vo2/activity"
)

func TestGarminActivityChanged(t *testing.T) {
	testCases := map[string]struct {
		stored  *garmin.ActivityDetail
		current *garmin.ActivityDetail
		changed bool
	}{
		"unchanged": {
			stored:  newGarminActivityDetail(t, "Morning Run", "2026-09-01T10:00:00.000", 10000),
			current: newGarminActivityDetail(t, "Morning Run", "2026-09-01T10:00:00.000", 10000),
			changed: false,
		},
		"updated timestamp": {
			stored:  newGarminActivityDetail(t, "Morning Run", "2026-09-01T10:00:00.000", 10000),
			current: newGarminActivityDetail(t, "Morning Run", "2026-09-01T11:00:00.000", 10000),
			changed: true,
		},
		"updated name": {
			stored:  newGarminActivityDetail(t, "Morning Run", "2026-09-01T10:00:00.000", 10000),
			current: newGarminActivityDetail(t, "Lunch Run", "2026-09-01T10:00:00.000", 10000),
			changed: true,
		},
		"updated distance without timestamp": {
			stored:  newGarminActivityDetail(t, "Morning Run", "", 10000),
			current: newGarminActivityDetail(t, "Morning Run", "", 10001),
			changed: true,
		},
		"unchanged without timestamp": {
			stored:  newGarminActivityDetail(t, "Morning Run", "", 10000),
			current: newGarminActivityDetail(t, "Morning Run", "", 10000),
			changed: false,
		},
		"stored missing timestamp": {
			stored:  newGarminActivityDetail(t, "Morning Run", "", 10000),
			current: newGarminActivityDetail(t, "Morning Run", "2026-09-01T10:00:00.000", 10000),
			changed: true,
		},
		"current missing timestamp": {
			stored:  newGarminActivityDetail(t, "Morning Run", "2026-09-01T10:00:00.000", 10000),
			current: newGarminActivityDetail(t, "Morning Run", "", 10000),
			changed: false,
		},
	}

	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(testCase.stored)
			if err != nil {
				t.Fatalf("failed to marshal stored activity: %v", err)
			}

			existing := &activity.ProviderActivityRawData{Data: data}

			changed, err := garminActivityChanged(existing, testCase.current)
			if err != nil {
				t.Fatalf("failed to compare activities: %v", err)
			}

			if changed != testCase.changed {
				t.Errorf("expected changed to be %t, got %t", testCase.changed, changed)
			}
		})
	}
}

func TestGarminActivityChangedInvalidStoredData(t *testing.T) {
	existing := &activity.ProviderActivityRawData{Data: json.RawMessage(`{`)}
	current := newGarminActivityDetail(t, "Morning Run", "2026-09-01T10:00:00.000", 10000)

	changed, err := garminActivityChanged(existing, current)
	if err == nil {
		t.Fatal("expected an error")
	}

	if !changed {
		t.Error("expected activity to be marked as changed")
	}
}

func newGarminActivityDetail(t *testing.T, name, lastUpdateDate string, distance float64) *garmin.ActivityDetail {
	t.Helper()

	metadata := `{}`
	if lastUpdateDate != "" {
		metadata = fmt.Sprintf(`{"lastUpdateDate":%q}`, lastUpdateDate)
	}

	data := fmt.Sprintf(`{
		"activityName": %q,
		"description": "Easy run",
		"locationName": "Lisbon",
		"activityTypeDTO": {"typeId": 1, "typeKey": "running", "parentTypeId": 17},
		"summaryDTO": {
			"startTimeGMT": "2026-08-31 22:01:18",
			"duration": 2400.9,
			"movingDuration": 2396.9,
			"elapsedDuration": 2404.9,
			"distance": %f,
			"elevationGain": 120.5,
			"elevationLoss": 118.2,
			"averageSpeed": 4.168,
			"averageHR": 150.4,
			"maxHR": 178
		},
		"metadataDTO": %s
	}`, name, distance, metadata)

	var detail garmin.ActivityDetail
	if err := json.Unmarshal([]byte(data), &detail); err != nil {
		t.Fatalf("failed to unmarshal activity detail: %v", err)
	}

	return &detail
}
