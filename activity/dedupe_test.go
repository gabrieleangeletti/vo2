package activity

import (
	"testing"

	"github.com/google/uuid"

	"github.com/gabrieleangeletti/stride"
)

func TestSportFamily(t *testing.T) {
	tests := []struct {
		name     string
		sport    stride.Sport
		expected []stride.Sport
	}{
		{
			name:     "running",
			sport:    stride.SportRunning,
			expected: []stride.Sport{stride.SportRunning, stride.SportTrailRunning},
		},
		{
			name:     "trail running",
			sport:    stride.SportTrailRunning,
			expected: []stride.Sport{stride.SportRunning, stride.SportTrailRunning},
		},
		{
			name:     "cycling",
			sport:    stride.SportCycling,
			expected: []stride.Sport{stride.SportCycling, stride.SportGravelCycling},
		},
		{
			name:     "swimming",
			sport:    stride.SportSwimming,
			expected: []stride.Sport{stride.SportSwimming},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := SportFamily(test.sport)

			if len(got) != len(test.expected) {
				t.Fatalf("expected %v, got %v", test.expected, got)
			}

			for i := range got {
				if got[i] != test.expected[i] {
					t.Fatalf("expected %v, got %v", test.expected, got)
				}
			}
		})
	}
}

func TestSelectMatchCandidate(t *testing.T) {
	base := &EnduranceActivity{
		Sport:       stride.SportRunning,
		ElapsedTime: 3600,
		Distance:    10000,
	}

	tests := []struct {
		name       string
		activity   *EnduranceActivity
		candidates []*MatchCandidate
		expected   string
	}{
		{
			name:     "route match wins over duration",
			activity: base,
			candidates: []*MatchCandidate{{
				ID:                  matchUUID("route"),
				Sport:               stride.SportRunning,
				ElapsedTime:         1800,
				Distance:            5000,
				TimeDiffSeconds:     30,
				RouteDistanceMeters: 120,
			}},
			expected: "route",
		},
		{
			name:     "route mismatch does not match",
			activity: base,
			candidates: []*MatchCandidate{{
				ID:                  matchUUID("route"),
				Sport:               stride.SportRunning,
				ElapsedTime:         3600,
				Distance:            10000,
				TimeDiffSeconds:     30,
				RouteDistanceMeters: 400,
			}},
			expected: "",
		},
		{
			name:     "fallback on duration and distance",
			activity: base,
			candidates: []*MatchCandidate{{
				ID:                  matchUUID("fallback"),
				Sport:               stride.SportRunning,
				ElapsedTime:         3580,
				Distance:            10050,
				TimeDiffSeconds:     20,
				RouteDistanceMeters: -1,
			}},
			expected: "fallback",
		},
		{
			name:     "fallback duration too different",
			activity: base,
			candidates: []*MatchCandidate{{
				ID:                  matchUUID("fallback"),
				Sport:               stride.SportRunning,
				ElapsedTime:         4200,
				Distance:            10050,
				TimeDiffSeconds:     20,
				RouteDistanceMeters: -1,
			}},
			expected: "",
		},
		{
			name:     "fallback distance too different",
			activity: base,
			candidates: []*MatchCandidate{{
				ID:                  matchUUID("fallback"),
				Sport:               stride.SportRunning,
				ElapsedTime:         3600,
				Distance:            12000,
				TimeDiffSeconds:     20,
				RouteDistanceMeters: -1,
			}},
			expected: "",
		},
		{
			name:     "running matches trail running",
			activity: base,
			candidates: []*MatchCandidate{{
				ID:                  matchUUID("trail"),
				Sport:               stride.SportTrailRunning,
				ElapsedTime:         3600,
				Distance:            10000,
				TimeDiffSeconds:     20,
				RouteDistanceMeters: -1,
			}},
			expected: "trail",
		},
		{
			name:     "different sport does not match",
			activity: base,
			candidates: []*MatchCandidate{{
				ID:                  matchUUID("cycling"),
				Sport:               stride.SportCycling,
				ElapsedTime:         3600,
				Distance:            10000,
				TimeDiffSeconds:     20,
				RouteDistanceMeters: -1,
			}},
			expected: "",
		},
		{
			name:     "start time outside window does not match",
			activity: base,
			candidates: []*MatchCandidate{{
				ID:                  matchUUID("route"),
				Sport:               stride.SportRunning,
				ElapsedTime:         3600,
				Distance:            10000,
				TimeDiffSeconds:     int(MaxMatchStartDiff.Seconds()) + 1,
				RouteDistanceMeters: 10,
			}},
			expected: "",
		},
		{
			name: "manual activity requires exact match",
			activity: &EnduranceActivity{
				Sport:       stride.SportRunning,
				ElapsedTime: 3600,
				Distance:    10000,
				IsManual:    true,
			},
			candidates: []*MatchCandidate{{
				ID:                  matchUUID("manual"),
				Sport:               stride.SportRunning,
				ElapsedTime:         3700,
				Distance:            10000,
				TimeDiffSeconds:     30,
				RouteDistanceMeters: -1,
			}},
			expected: "",
		},
		{
			name: "manual activity with exact start and elapsed matches",
			activity: &EnduranceActivity{
				Sport:       stride.SportRunning,
				ElapsedTime: 3600,
				Distance:    10000,
				IsManual:    true,
			},
			candidates: []*MatchCandidate{{
				ID:                  matchUUID("manual"),
				Sport:               stride.SportRunning,
				ElapsedTime:         3610,
				Distance:            10000,
				TimeDiffSeconds:     30,
				RouteDistanceMeters: -1,
			}},
			expected: "manual",
		},
		{
			name:     "route match preferred over earlier fallback",
			activity: base,
			candidates: []*MatchCandidate{
				{
					ID:                  matchUUID("fallback"),
					Sport:               stride.SportRunning,
					ElapsedTime:         3600,
					Distance:            10000,
					TimeDiffSeconds:     5,
					RouteDistanceMeters: -1,
				},
				{
					ID:                  matchUUID("route"),
					Sport:               stride.SportRunning,
					ElapsedTime:         3600,
					Distance:            10000,
					TimeDiffSeconds:     60,
					RouteDistanceMeters: 200,
				},
			},
			expected: "route",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			match := SelectMatchCandidate(test.activity, test.candidates)

			if test.expected == "" {
				if match != nil {
					t.Fatalf("expected no match, got %s", match.ID)
				}

				return
			}

			if match == nil {
				t.Fatalf("expected match %s, got none", test.expected)
			}

			if match.ID.String() != matchUUID(test.expected).String() {
				t.Fatalf("expected match %s, got %s", test.expected, match.ID)
			}
		})
	}
}

func TestSummaryRouteFromTimeseries(t *testing.T) {
	point := func(lat, lon float64) stride.ActivityTimeseriesEntry {
		return stride.ActivityTimeseriesEntry{
			Latitude:  stride.Optional[float64]{Value: lat, Valid: true},
			Longitude: stride.Optional[float64]{Value: lon, Valid: true},
		}
	}

	t.Run("nil timeseries", func(t *testing.T) {
		if got := SummaryRouteFromTimeseries(nil); got != "" {
			t.Fatalf("expected empty route, got %q", got)
		}
	})

	t.Run("not enough points", func(t *testing.T) {
		ts := &stride.ActivityTimeseries{Data: []stride.ActivityTimeseriesEntry{point(1, 1)}}

		if got := SummaryRouteFromTimeseries(ts); got != "" {
			t.Fatalf("expected empty route, got %q", got)
		}
	})

	t.Run("builds lon lat linestring", func(t *testing.T) {
		ts := &stride.ActivityTimeseries{Data: []stride.ActivityTimeseriesEntry{
			point(1, 2),
			{},
			point(3, 4),
		}}

		got := SummaryRouteFromTimeseries(ts)
		expected := "LINESTRING(2.000000 1.000000, 4.000000 3.000000)"

		if got != expected {
			t.Fatalf("expected %q, got %q", expected, got)
		}
	})
}

func matchUUID(name string) uuid.UUID {
	var id uuid.UUID
	copy(id[:], name)

	return id
}
