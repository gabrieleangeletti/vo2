package internal

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/gabrieleangeletti/stride"
	"github.com/gabrieleangeletti/vo2/activity"
	"github.com/gabrieleangeletti/vo2/internal/generated/models"
	"github.com/gabrieleangeletti/vo2/provider"
	"github.com/gabrieleangeletti/vo2/store"
)

type ReconcileResult struct {
	Merged   int
	Promoted int
}

func ReconcileAthleteActivities(ctx context.Context, db *sqlx.DB, st store.Store, athleteID uuid.UUID) (*ReconcileResult, error) {
	q := models.New(db)

	activities, err := st.ListAthleteActivitiesEndurance(ctx, 0, athleteID)
	if err != nil {
		return nil, err
	}

	parent := make(map[uuid.UUID]uuid.UUID, len(activities))
	for _, act := range activities {
		parent[act.ID] = act.ID
	}

	var find func(uuid.UUID) uuid.UUID
	find = func(id uuid.UUID) uuid.UUID {
		if parent[id] == id {
			return id
		}

		root := find(parent[id])
		parent[id] = root

		return root
	}

	union := func(a, b uuid.UUID) {
		rootA, rootB := find(a), find(b)
		if rootA == rootB {
			return
		}

		if rootA.String() < rootB.String() {
			parent[rootB] = rootA
		} else {
			parent[rootA] = rootB
		}
	}

	for _, act := range activities {
		candidates, err := q.FindActivityEnduranceCandidates(ctx, models.FindActivityEnduranceCandidatesParams{
			AthleteID:          athleteID,
			Sports:             sportStrings(activity.SportFamily(act.Sport)),
			StartTime:          act.StartTime,
			MaxTimeDiffSeconds: int32(activity.MaxMatchStartDiff / time.Second),
			SummaryRoute:       act.SummaryRoute,
		})
		if err != nil {
			return nil, err
		}

		for _, candidate := range matchCandidates(candidates) {
			if candidate.ID == act.ID {
				continue
			}

			if _, ok := parent[candidate.ID]; !ok {
				continue
			}

			if activity.SelectMatchCandidate(act, []*activity.MatchCandidate{candidate}) != nil {
				union(act.ID, candidate.ID)
			}
		}
	}

	byID := make(map[uuid.UUID]*activity.EnduranceActivity, len(activities))
	for _, act := range activities {
		byID[act.ID] = act
	}

	providers, err := provider.GetMap(ctx, db)
	if err != nil {
		return nil, err
	}

	priorities := make(map[int]int, len(providers))
	for id, prov := range providers {
		priorities[id] = prov.Priority
	}

	groups := make(map[uuid.UUID][]uuid.UUID, len(activities))
	for _, act := range activities {
		root := find(act.ID)
		groups[root] = append(groups[root], act.ID)
	}

	result := &ReconcileResult{}

	for _, group := range groups {
		if len(group) < 2 {
			continue
		}

		survivor := chooseSurvivor(group, byID, priorities)

		for _, id := range group {
			if id == survivor {
				continue
			}

			if err := mergeActivityEndurance(ctx, db, survivor, id); err != nil {
				return nil, err
			}

			result.Merged++
			slog.Info("Merged duplicate activities", "athleteId", athleteID, "survivor", survivor, "duplicate", id)
		}
	}

	remaining, err := st.ListAthleteActivitiesEndurance(ctx, 0, athleteID)
	if err != nil {
		return nil, err
	}

	ids := make([]uuid.UUID, len(remaining))
	for i, act := range remaining {
		ids[i] = act.ID
	}

	sources, err := q.ListActivityEnduranceSources(ctx, ids)
	if err != nil {
		return nil, err
	}

	sourcesByActivity := make(map[uuid.UUID][]models.ListActivityEnduranceSourcesRow, len(remaining))
	for _, source := range sources {
		sourcesByActivity[source.ActivityEnduranceID] = append(sourcesByActivity[source.ActivityEnduranceID], source)
	}

	for activityID, activitySources := range sourcesByActivity {
		if len(activitySources) == 0 || activitySources[0].IsPrimary {
			continue
		}

		best := activitySources[0]

		if _, err := db.ExecContext(ctx, "UPDATE vo2.provider_activity_raw_data SET is_primary = FALSE WHERE activity_endurance_id = $1", activityID); err != nil {
			return nil, err
		}

		raw, err := st.GetProviderActivityRaw(ctx, best.ID)
		if err != nil {
			return nil, err
		}

		prov, err := provider.GetByID(db, int(best.ProviderID))
		if err != nil {
			return nil, err
		}

		if _, err := NormalizeActivity(ctx, db, st, prov, raw); err != nil {
			return nil, err
		}

		result.Promoted++
		slog.Info("Promoted activity source", "athleteId", athleteID, "activityId", activityID, "provider", prov.Slug)
	}

	return result, nil
}

func chooseSurvivor(ids []uuid.UUID, activities map[uuid.UUID]*activity.EnduranceActivity, priorities map[int]int) uuid.UUID {
	survivor := ids[0]

	for _, id := range ids[1:] {
		if isBetterSurvivor(id, survivor, activities, priorities) {
			survivor = id
		}
	}

	return survivor
}

func isBetterSurvivor(a, b uuid.UUID, activities map[uuid.UUID]*activity.EnduranceActivity, priorities map[int]int) bool {
	actA := activities[a]
	actB := activities[b]

	priorityA := priorities[actA.ProviderID]
	priorityB := priorities[actB.ProviderID]

	if priorityA != priorityB {
		return priorityA > priorityB
	}

	if !actA.CreatedAt.Equal(actB.CreatedAt) {
		return actA.CreatedAt.Before(actB.CreatedAt)
	}

	return a.String() < b.String()
}

func mergeActivityEndurance(ctx context.Context, db *sqlx.DB, survivor, duplicate uuid.UUID) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "UPDATE vo2.provider_activity_raw_data SET is_primary = FALSE WHERE activity_endurance_id = $1", duplicate); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, "UPDATE vo2.provider_activity_raw_data SET activity_endurance_id = $1 WHERE activity_endurance_id = $2", survivor, duplicate); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `
	INSERT INTO vo2.activities_endurance_tags (activity_id, tag_id)
	SELECT $1, tag_id
	FROM vo2.activities_endurance_tags
	WHERE activity_id = $2
	ON CONFLICT DO NOTHING
	`, survivor, duplicate); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, "DELETE FROM vo2.activities_endurance_tags WHERE activity_id = $1", duplicate); err != nil {
		return err
	}

	var survivorHasAnalysis bool
	if err := tx.GetContext(ctx, &survivorHasAnalysis, "SELECT EXISTS(SELECT 1 FROM vo2.activities_threshold_analysis WHERE activity_endurance_id = $1)", survivor); err != nil {
		return err
	}

	if survivorHasAnalysis {
		if _, err := tx.ExecContext(ctx, "DELETE FROM vo2.activities_threshold_analysis WHERE activity_endurance_id = $1", duplicate); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, "UPDATE vo2.activities_threshold_analysis SET activity_endurance_id = $1 WHERE activity_endurance_id = $2", survivor, duplicate); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx, "DELETE FROM vo2.activities_endurance WHERE id = $1", duplicate); err != nil {
		return err
	}

	return tx.Commit()
}

func sportStrings(sports []stride.Sport) []string {
	result := make([]string, len(sports))
	for i, sport := range sports {
		result[i] = string(sport)
	}

	return result
}

func matchCandidates(rows []models.FindActivityEnduranceCandidatesRow) []*activity.MatchCandidate {
	candidates := make([]*activity.MatchCandidate, len(rows))
	for i, row := range rows {
		candidates[i] = &activity.MatchCandidate{
			ID:                  row.ID,
			Sport:               stride.Sport(row.Sport),
			ElapsedTime:         int(row.ElapsedTime),
			Distance:            int(row.Distance),
			IsManual:            row.IsManual,
			TimeDiffSeconds:     int(row.TimeDiffSeconds),
			RouteDistanceMeters: row.RouteDistanceMeters,
			PrimaryPriority:     row.PrimaryPriority,
		}
	}

	return candidates
}
