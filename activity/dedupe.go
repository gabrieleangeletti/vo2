package activity

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/gabrieleangeletti/stride"
)

const (
	MaxMatchStartDiff          = 5 * time.Minute
	exactMatchStartDiff        = time.Minute
	matchRouteToleranceMeters  = 250
	matchDurationToleranceSecs = 120
	matchDurationToleranceRate = 0.02
	matchDistanceToleranceMtrs = 250
	matchDistanceToleranceRate = 0.02
	exactMatchDurationRate     = 0.01
	maxRoutePoints             = 500
)

func SportFamily(sport stride.Sport) []stride.Sport {
	switch sport {
	case stride.SportRunning, stride.SportTrailRunning:
		return []stride.Sport{stride.SportRunning, stride.SportTrailRunning}
	case stride.SportCycling, stride.SportGravelCycling:
		return []stride.Sport{stride.SportCycling, stride.SportGravelCycling}
	default:
		return []stride.Sport{sport}
	}
}

func sameSportFamily(a, b stride.Sport) bool {
	for _, s := range SportFamily(a) {
		if s == b {
			return true
		}
	}

	return false
}

type MatchCandidate struct {
	ID                  uuid.UUID
	Sport               stride.Sport
	ElapsedTime         int
	Distance            int
	IsManual            bool
	TimeDiffSeconds     int
	RouteDistanceMeters float64
	PrimaryPriority     int32
}

func SelectMatchCandidate(act *EnduranceActivity, candidates []*MatchCandidate) *MatchCandidate {
	var best *MatchCandidate
	var bestRouteDistance float64
	bestIsRoute := false

	for _, candidate := range candidates {
		if !sameSportFamily(act.Sport, candidate.Sport) {
			continue
		}

		if time.Duration(candidate.TimeDiffSeconds)*time.Second > MaxMatchStartDiff {
			continue
		}

		if act.IsManual || candidate.IsManual {
			exact := time.Duration(candidate.TimeDiffSeconds)*time.Second <= exactMatchStartDiff &&
				withinRelativeTolerance(act.ElapsedTime, candidate.ElapsedTime, exactMatchDurationRate)
			if !exact {
				continue
			}
		}

		if candidate.RouteDistanceMeters >= 0 {
			if candidate.RouteDistanceMeters > matchRouteToleranceMeters {
				continue
			}

			if !bestIsRoute || candidate.RouteDistanceMeters < bestRouteDistance {
				best = candidate
				bestIsRoute = true
				bestRouteDistance = candidate.RouteDistanceMeters
			}

			continue
		}

		if best != nil {
			continue
		}

		if !withinAbsoluteOrRelativeTolerance(act.ElapsedTime, candidate.ElapsedTime, matchDurationToleranceSecs, matchDurationToleranceRate) {
			continue
		}

		if act.Distance > 0 && candidate.Distance > 0 &&
			!withinAbsoluteOrRelativeTolerance(act.Distance, candidate.Distance, matchDistanceToleranceMtrs, matchDistanceToleranceRate) {
			continue
		}

		best = candidate
	}

	return best
}

func withinRelativeTolerance(value, reference int, rate float64) bool {
	return math.Abs(float64(value-reference)) <= math.Abs(float64(reference))*rate
}

func withinAbsoluteOrRelativeTolerance(value, reference int, absolute, rate float64) bool {
	diff := math.Abs(float64(value - reference))

	return diff <= absolute || diff <= math.Abs(float64(reference))*rate
}

func SummaryRouteFromTimeseries(ts *stride.ActivityTimeseries) string {
	if ts == nil {
		return ""
	}

	points := make([]stride.ActivityTimeseriesEntry, 0, len(ts.Data))
	for _, entry := range ts.Data {
		if entry.HasGPS() {
			points = append(points, entry)
		}
	}

	if len(points) < 2 {
		return ""
	}

	step := 1
	if len(points) > maxRoutePoints {
		step = len(points)/maxRoutePoints + 1
	}

	coords := make([]string, 0, len(points)/step+1)
	for i := 0; i < len(points); i += step {
		coords = append(coords, fmt.Sprintf("%f %f", points[i].Longitude.Value, points[i].Latitude.Value))
	}

	last := points[len(points)-1]
	if (len(points)-1)%step != 0 {
		coords = append(coords, fmt.Sprintf("%f %f", last.Longitude.Value, last.Latitude.Value))
	}

	return "LINESTRING(" + strings.Join(coords, ", ") + ")"
}
