package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/gabrieleangeletti/stride"
	"github.com/gabrieleangeletti/vo2"
	"github.com/gabrieleangeletti/vo2/activity"
	"github.com/gabrieleangeletti/vo2/internal/generated/models"
	"github.com/gabrieleangeletti/vo2/provider"
)

// Reader defines the interface for read-only database operations.
// It's implemented by Store.
type Reader interface {
	GetProviderActivityRaw(ctx context.Context, id uuid.UUID) (*activity.ProviderActivityRawData, error)
	GetActivityEndurance(ctx context.Context, id uuid.UUID) (*activity.EnduranceActivity, error)
	GetActivityTimeseries(ctx context.Context, act *activity.EnduranceActivity) (*stride.ActivityTimeseries, error)
	GetActivityWorkoutTimeseries(ctx context.Context, act *activity.EnduranceActivity) (*stride.ActivityTimeseries, error)
	GetActivityGPXFromMemory(ctx context.Context, act *activity.EnduranceActivity) (*stride.Activity, *stride.ActivityTimeseries, error)
	GetActivityRawTimeseries(ctx context.Context, activityRaw *activity.ProviderActivityRawData, ts stride.ActivityTimeseriesConvertible) error
	ListAthleteActivitiesEndurance(ctx context.Context, providerID int, athleteID uuid.UUID) ([]*activity.EnduranceActivity, error)
	ListAthleteActivitiesEnduranceByIDs(ctx context.Context, ids []uuid.UUID) ([]*activity.EnduranceActivity, error)
	ListActivitiesEnduranceByTag(ctx context.Context, providerID int, athleteID uuid.UUID, tag string) ([]*activity.EnduranceActivity, error)
	GetActivityTags(ctx context.Context, activityID uuid.UUID) ([]*activity.ActivityTag, error)
	GetAthlete(ctx context.Context, athleteID uuid.UUID) (*vo2.Athlete, error)
	GetAthleteCurrentMeasurements(ctx context.Context, athleteID uuid.UUID) (*vo2.AthleteCurrentMeasurements, error)
	GetAthleteVolume(ctx context.Context, params vo2.GetAthleteVolumeParams) (map[stride.Sport][]*vo2.AthleteVolumeData, error)
	GetAthleteYTDVolume(ctx context.Context, params vo2.GetAthleteYTDVolumeParams) (*vo2.AthleteTotalRunningVolume, error)
}

// Store defines the interface for read and write database operations.
// It's implemented by Store.
type Store interface {
	Reader
	UpsertAthlete(ctx context.Context, arg *vo2.Athlete) (*vo2.Athlete, error)
	UpsertActivityEndurance(ctx context.Context, arg *activity.EnduranceActivity) (*activity.EnduranceActivity, error)
	UploadRawActivityDetails(ctx context.Context, provider stride.Provider, activityRaw *activity.ProviderActivityRawData, ts stride.ActivityTimeseriesConvertible) error
	UploadActivityGPX(ctx context.Context, act *activity.EnduranceActivity, strideActivity *stride.Activity, timeseries *stride.ActivityTimeseries) (string, error)
	UploadActivityFile(ctx context.Context, provider stride.Provider, activityRawID uuid.UUID, filename string, data []byte) (string, error)
	StoreActivityEndurance(ctx context.Context, provider stride.Provider, activityRaw *activity.ProviderActivityRawData, rawAct stride.ActivityConvertible, ts stride.ActivityTimeseriesConvertible) (*activity.EnduranceActivity, error)
	UpsertActivityThresholdAnalysis(ctx context.Context, arg *activity.ThresholdAnalysis) (*activity.ThresholdAnalysis, error)
	DeleteActivityThresholdAnalysis(ctx context.Context, activityID uuid.UUID) error
	UpsertTagsAndLinkActivity(ctx context.Context, a *activity.EnduranceActivity, tags []*activity.ActivityTag) error
	SaveProviderActivityRawData(ctx context.Context, arg *activity.ProviderActivityRawData) (uuid.UUID, error)
}

// store provides the implementation of the Store interface.
// It uses a pgx connection pool and sqlc-generated queries.
type store struct {
	db  *sqlx.DB
	obj ObjectStore
	q   *models.Queries
}

func NewReader(db *sqlx.DB) (Reader, error) {
	obj, err := newS3ObjectStore()
	if err != nil {
		return nil, err
	}

	return &store{
		db:  db,
		obj: obj,
		q:   models.New(db),
	}, nil
}

// NewStore creates a new store instance.
func NewStore(db *sqlx.DB) (Store, error) {
	obj, err := newS3ObjectStore()
	if err != nil {
		return nil, err
	}

	return &store{
		db:  db,
		obj: obj,
		q:   models.New(db),
	}, nil
}

func (s *store) UpsertAthlete(ctx context.Context, arg *vo2.Athlete) (*vo2.Athlete, error) {
	res, err := s.q.UpsertAthlete(ctx, arg.ToUpsertParams())
	if err != nil {
		return nil, err
	}

	return newAthlete(res), nil
}

func (s *store) GetAthlete(ctx context.Context, athleteID uuid.UUID) (*vo2.Athlete, error) {
	res, err := s.q.GetAthleteByID(ctx, athleteID)
	if err != nil {
		return nil, err
	}

	return newAthlete(res), nil
}

// GetAthleteCurrentMeasurements retrieves the current measurements for an athlete.
func (s *store) GetAthleteCurrentMeasurements(ctx context.Context, athleteID uuid.UUID) (*vo2.AthleteCurrentMeasurements, error) {
	res, err := s.q.GetAthleteCurrentMeasurements(ctx, athleteID)
	if err != nil {
		return nil, err
	}

	return newAthleteCurrentMeasurements(res), nil
}

func (s *store) UpsertActivityThresholdAnalysis(ctx context.Context, arg *activity.ThresholdAnalysis) (*activity.ThresholdAnalysis, error) {
	res, err := s.q.UpsertActivityThresholdAnalysis(ctx, arg.ToUpsertParams())
	if err != nil {
		return nil, err
	}

	return activity.NewActivityThresholdAnalysis(res), nil
}

func (s *store) DeleteActivityThresholdAnalysis(ctx context.Context, activityID uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM vo2.activities_threshold_analysis WHERE activity_endurance_id = $1", activityID)
	return err
}

// UpsertActivityEndurance inserts or updates an endurance activity.
func (s *store) UpsertActivityEndurance(ctx context.Context, arg *activity.EnduranceActivity) (*activity.EnduranceActivity, error) {
	res, err := s.q.UpsertActivityEndurance(ctx, arg.ToUpsertParams())
	if err != nil {
		return nil, err
	}

	return activity.NewEnduranceActivity(res), nil
}

// UploadRawActivityDetails uploads raw activity details (e.g. activity streams for Strava) to the object storage.
func (s *store) UploadRawActivityDetails(ctx context.Context, provider stride.Provider, activityRaw *activity.ProviderActivityRawData, streams stride.ActivityTimeseriesConvertible) error {
	streamData, err := json.Marshal(streams)
	if err != nil {
		return err
	}

	objectKey := fmt.Sprintf("activity_details/%s/raw/%s.json", provider, activityRaw.ID)

	res, err := s.obj.UploadObject(ctx, objectKey, streamData, nil)
	if err != nil {
		return err
	}

	activityRaw.DetailedActivityURI = sql.NullString{
		String: res.Location,
		Valid:  true,
	}

	err = activityRaw.Save(ctx, s.db)
	if err != nil {
		return err
	}

	return nil
}

// UploadActivityGPX generates a GPX file for an endurance activity, uploads it to the object storage, and returns its URL.
func (s *store) UploadActivityGPX(ctx context.Context, act *activity.EnduranceActivity, strideActivity *stride.Activity, timeseries *stride.ActivityTimeseries) (string, error) {
	gpxData, err := stride.CreateGPXFileInMemory(strideActivity, timeseries)
	if err != nil {
		return "", err
	}

	objectKey := fmt.Sprintf("activity_details/%s/gpx/%s.gpx", strideActivity.Provider, act.ID)

	res, err := s.obj.UploadObject(ctx, objectKey, gpxData, nil)
	if err != nil {
		return "", err
	}

	return res.Location, nil
}

// UploadActivityFile uploads an original provider activity file (e.g. FIT or GPX) to the object storage.
func (s *store) UploadActivityFile(ctx context.Context, provider stride.Provider, activityRawID uuid.UUID, filename string, data []byte) (string, error) {
	objectKey := fmt.Sprintf("activity_details/%s/files/%s/%s", provider, activityRawID, filename)

	res, err := s.obj.UploadObject(ctx, objectKey, data, nil)
	if err != nil {
		return "", err
	}

	return res.Location, nil
}

// StoreActivityEndurance is a higher-level function that does the e2e storing of an endurance activity.
//
// * Converts the raw provider activity into the standardized format.
// * Matches the activity against existing canonical activities of the same athlete.
// * Generates and uploads the activity's GPX file when the source becomes the primary one.
// * Calculates the activity's HR metrics when the source becomes the primary one.
// * Upserts the canonical activity and links the provider source to it.
func (s *store) StoreActivityEndurance(ctx context.Context, providerSlug stride.Provider, activityRaw *activity.ProviderActivityRawData, rawAct stride.ActivityConvertible, ts stride.ActivityTimeseriesConvertible) (*activity.EnduranceActivity, error) {
	act, err := activityRaw.ToEnduranceActivity(providerSlug)
	if err != nil {
		if !(errors.Is(err, stride.ErrActivityIsNotEndurance) || errors.Is(err, stride.ErrUnsupportedSportType)) {
			return nil, err
		}
		return nil, nil
	}

	strideActivity, err := rawAct.ToActivity()
	if err != nil {
		return nil, err
	}

	timeseries, err := ts.ToTimeseries(strideActivity.StartTime)
	if err != nil {
		return nil, err
	}

	if act.SummaryRoute == "" {
		act.SummaryRoute = activity.SummaryRouteFromTimeseries(timeseries)
	}

	prov, err := provider.GetByID(s.db, activityRaw.ProviderID)
	if err != nil {
		return nil, err
	}

	isPrimary := true

	// We reuse the existing canonical ID, if the source was already normalized, to ensure the GPX file URI matches the DB ID.
	if activityRaw.ActivityEnduranceID.Valid {
		act.ID = activityRaw.ActivityEnduranceID.UUID
		isPrimary = activityRaw.IsPrimary

		if !isPrimary {
			currentPrimary, err := s.q.GetActivityEndurancePrimarySource(ctx, act.ID)
			if err != nil {
				if !errors.Is(err, sql.ErrNoRows) {
					return nil, err
				}

				isPrimary = true
			} else {
				isPrimary = prov.Priority > int(currentPrimary.Priority)
			}
		}
	} else {
		candidates, err := s.q.FindActivityEnduranceCandidates(ctx, models.FindActivityEnduranceCandidatesParams{
			AthleteID:          act.AthleteID,
			Sports:             sportStrings(activity.SportFamily(act.Sport)),
			StartTime:          act.StartTime,
			MaxTimeDiffSeconds: int32(activity.MaxMatchStartDiff / time.Second),
			SummaryRoute:       act.SummaryRoute,
		})
		if err != nil {
			return nil, err
		}

		match := activity.SelectMatchCandidate(act, newMatchCandidates(candidates))
		if match != nil {
			act.ID = match.ID
			isPrimary = prov.Priority > int(match.PrimaryPriority)
		} else {
			act.ID, err = uuid.NewV7()
			if err != nil {
				return nil, err
			}
		}
	}

	if isPrimary {
		act.ProviderID = prov.ID

		if err := s.enrichActivityEndurance(ctx, act, strideActivity, timeseries); err != nil {
			return nil, err
		}
	}

	tags := act.ExtractActivityTags()
	act.ApplyTreadmillOverrides(tags)
	act.Tags = tags

	tx, err := s.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	qtx := models.New(tx)

	var result *activity.EnduranceActivity

	if isPrimary {
		if !activityRaw.IsPrimary {
			if err := qtx.ClearPrimaryProviderActivity(ctx, act.ID); err != nil {
				return nil, err
			}
		}

		res, err := qtx.UpsertActivityEndurance(ctx, act.ToUpsertParams())
		if err != nil {
			return nil, err
		}

		result = activity.NewEnduranceActivity(res)
	}

	err = qtx.SetProviderActivitySource(ctx, models.SetProviderActivitySourceParams{
		ActivityEnduranceID: act.ID,
		IsPrimary:           isPrimary,
		ID:                  activityRaw.ID,
	})
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	if result == nil {
		result, err = s.GetActivityEndurance(ctx, act.ID)
		if err != nil {
			return nil, err
		}
	}

	result.Tags = tags

	return result, nil
}

func (s *store) enrichActivityEndurance(ctx context.Context, act *activity.EnduranceActivity, strideActivity *stride.Activity, timeseries *stride.ActivityTimeseries) error {
	if len(timeseries.Data) == 0 {
		return nil
	}

	gpxFileURI, err := s.UploadActivityGPX(ctx, act, strideActivity, timeseries)
	if err != nil {
		return err
	}

	if act.GpxFileURI == "" {
		act.GpxFileURI = gpxFileURI
	}

	hrMetrics, err := timeseries.HRMetrics()
	if err != nil {
		return err
	}
	act.AvgHR = hrMetrics.AvgHR
	act.MaxHR = hrMetrics.MaxHR

	measurements, err := s.GetAthleteCurrentMeasurements(ctx, act.AthleteID)
	if err != nil {
		return nil
	}

	baseline := stride.AthleteBaseline{
		MaxHR:     int(measurements.MaxHrValue),
		RestingHR: int(measurements.RestingHrValue),
		AeTHR:     int(measurements.Lt1Value),
		AnTHR:     int(measurements.Lt2Value),
	}

	timeInZones, err := stride.ComputeTimeInZones(timeseries, baseline)
	if err != nil {
		return nil
	}

	data, err := json.Marshal(timeInZones)
	if err != nil {
		return nil
	}

	act.HrZoneDistribution = data

	return nil
}

func sportStrings(sports []stride.Sport) []string {
	result := make([]string, len(sports))
	for i, sport := range sports {
		result[i] = string(sport)
	}

	return result
}

func newMatchCandidates(rows []models.FindActivityEnduranceCandidatesRow) []*activity.MatchCandidate {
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

func (s *store) GetProviderActivityRaw(ctx context.Context, id uuid.UUID) (*activity.ProviderActivityRawData, error) {
	res, err := s.q.GetProviderActivityRaw(ctx, id)
	if err != nil {
		return nil, err
	}

	return activity.NewProviderActivityRawData(res), nil
}

// GetActivityEndurance retrieves an endurance activity by its ID.
func (s *store) GetActivityEndurance(ctx context.Context, id uuid.UUID) (*activity.EnduranceActivity, error) {
	res, err := s.q.GetActivityEndurance(ctx, id)
	if err != nil {
		return nil, err
	}

	act := activity.NewEnduranceActivity(res)

	if err := s.attachActivityProviders(ctx, []*activity.EnduranceActivity{act}); err != nil {
		return nil, err
	}

	return act, nil
}

func (s *store) attachActivityProviders(ctx context.Context, activities []*activity.EnduranceActivity) error {
	if len(activities) == 0 {
		return nil
	}

	providers, err := provider.GetMap(ctx, s.db)
	if err != nil {
		return err
	}

	ids := make([]uuid.UUID, len(activities))
	for i, act := range activities {
		ids[i] = act.ID
	}

	rows, err := s.q.ListActivityEnduranceProviders(ctx, ids)
	if err != nil {
		return err
	}

	providersByActivity := make(map[uuid.UUID][]*provider.Data, len(rows))
	for _, row := range rows {
		providersByActivity[row.ActivityEnduranceID] = append(providersByActivity[row.ActivityEnduranceID], &provider.Data{
			ID:   int(row.ID),
			Name: row.Name,
			Slug: row.Slug,
		})
	}

	for _, act := range activities {
		if prov, ok := providers[act.ProviderID]; ok {
			act.Provider = &provider.Data{ID: prov.ID, Name: prov.Name, Slug: prov.Slug}
		}

		act.Providers = providersByActivity[act.ID]
	}

	return nil
}

func (s *store) GetActivityTimeseries(ctx context.Context, act *activity.EnduranceActivity) (*stride.ActivityTimeseries, error) {
	if act.GpxFileURI == "" {
		return nil, activity.ErrNoGPXFile
	}

	data, err := s.obj.DownloadObject(ctx, act.GpxFileURI)
	if err != nil {
		return nil, err
	}

	_, ts, err := stride.ParseGPXFileFromMemory(data)
	if err != nil {
		return nil, err
	}

	return ts, nil
}

func (s *store) GetActivityWorkoutTimeseries(ctx context.Context, act *activity.EnduranceActivity) (*stride.ActivityTimeseries, error) {
	if act.FitFileURI != "" {
		data, err := s.obj.DownloadObject(ctx, act.FitFileURI)
		if err != nil {
			return nil, err
		}
		return stride.FITFileToActivityTimeseries(data)
	}

	if act.GpxFileURI != "" {
		data, err := s.obj.DownloadObject(ctx, act.GpxFileURI)
		if err != nil {
			return nil, err
		}
		_, ts, err := stride.ParseGPXFileFromMemory(data)
		if err != nil {
			return nil, err
		}
		return ts, nil
	}

	return nil, activity.ErrNoGPXFile
}

func (s *store) GetActivityGPXFromMemory(ctx context.Context, act *activity.EnduranceActivity) (*stride.Activity, *stride.ActivityTimeseries, error) {
	if act.GpxFileURI == "" {
		return nil, nil, activity.ErrNoGPXFile
	}

	data, err := s.obj.DownloadObject(ctx, act.GpxFileURI)
	if err != nil {
		return nil, nil, err
	}

	return stride.ParseGPXFileFromMemory(data)
}

// GetActivityRawTimeseries retrieves an activity's raw timeseries data.
//
// The data is unmarshalled into the provided timeseries object, which must be a pointer.
func (s *store) GetActivityRawTimeseries(ctx context.Context, activityRaw *activity.ProviderActivityRawData, ts stride.ActivityTimeseriesConvertible) error {
	if !activityRaw.DetailedActivityURI.Valid {
		return nil
	}

	data, err := s.obj.DownloadObject(ctx, activityRaw.DetailedActivityURI.String)
	if err != nil {
		return err
	}

	err = json.Unmarshal(data, ts)
	if err != nil {
		return err
	}

	return nil
}

func (s *store) ListAthleteActivitiesEndurance(ctx context.Context, providerID int, athleteID uuid.UUID) ([]*activity.EnduranceActivity, error) {
	res, err := s.q.ListAthleteActivitiesEndurance(ctx, models.ListAthleteActivitiesEnduranceParams{
		ProviderID: int32(providerID),
		AthleteID:  athleteID,
	})
	if err != nil {
		return nil, err
	}

	activities := make([]*activity.EnduranceActivity, len(res))
	for i, r := range res {
		activities[i] = activity.NewEnduranceActivity(r)
	}

	if err := s.attachActivityProviders(ctx, activities); err != nil {
		return nil, err
	}

	return activities, nil
}

func (s *store) ListAthleteActivitiesEnduranceByIDs(ctx context.Context, ids []uuid.UUID) ([]*activity.EnduranceActivity, error) {
	res, err := s.q.ListActivitiesEnduranceById(ctx, ids)
	if err != nil {
		return nil, err
	}

	activities := make([]*activity.EnduranceActivity, len(res))
	for i, r := range res {
		activities[i] = activity.NewEnduranceActivity(r)
	}

	if err := s.attachActivityProviders(ctx, activities); err != nil {
		return nil, err
	}

	return activities, nil
}

// ListActivitiesEnduranceByTag retrieves a list of activities by tag.
func (s *store) ListActivitiesEnduranceByTag(ctx context.Context, providerID int, athleteID uuid.UUID, tag string) ([]*activity.EnduranceActivity, error) {
	res, err := s.q.ListActivitiesEnduranceByTag(ctx, models.ListActivitiesEnduranceByTagParams{
		ProviderID: int32(providerID),
		AthleteID:  athleteID,
		Tag:        tag,
	})
	if err != nil {
		return nil, err
	}

	activities := make([]*activity.EnduranceActivity, len(res))
	for i, r := range res {
		activities[i] = activity.NewEnduranceActivity(r)
	}

	if err := s.attachActivityProviders(ctx, activities); err != nil {
		return nil, err
	}

	return activities, nil
}

// GetActivityTags retrieves all tags for a given activity.
func (s *store) GetActivityTags(ctx context.Context, activityID uuid.UUID) ([]*activity.ActivityTag, error) {
	res, err := s.q.GetActivityTags(ctx, activityID)
	if err != nil {
		return nil, err
	}

	tags := make([]*activity.ActivityTag, len(res))
	for i, r := range res {
		tags[i] = activity.NewActivityTag(r)
	}

	return tags, nil
}

func (s *store) UpsertTagsAndLinkActivity(ctx context.Context, a *activity.EnduranceActivity, tags []*activity.ActivityTag) error {
	if len(tags) == 0 {
		_, err := s.db.ExecContext(ctx, "DELETE FROM vo2.activities_endurance_tags WHERE activity_id = $1", a.ID)
		return err
	}

	var names []string
	var descriptions []string

	for _, tag := range tags {
		names = append(names, tag.Name)
		descriptions = append(descriptions, tag.Description)
	}

	query := `
	WITH upserted_tags AS (
		INSERT INTO vo2.activity_tags (name, description)
		SELECT unnest($1::text[]), unnest($2::text[])
		ON CONFLICT (name)
		DO UPDATE SET description = COALESCE(EXCLUDED.description, activity_tags.description)
		RETURNING id, name
	),
	removed_tags AS (
		DELETE FROM vo2.activities_endurance_tags
		WHERE activity_id = $3
			AND tag_id NOT IN (SELECT id FROM upserted_tags)
	)
	INSERT INTO vo2.activities_endurance_tags (activity_id, tag_id)
	SELECT $3, ut.id
	FROM upserted_tags ut
	ON CONFLICT DO NOTHING`

	_, err := s.db.ExecContext(ctx, query, names, descriptions, a.ID)
	if err != nil {
		return err
	}

	return nil
}

func (s *store) SaveProviderActivityRawData(ctx context.Context, arg *activity.ProviderActivityRawData) (uuid.UUID, error) {
	query := `
	INSERT INTO vo2.provider_activity_raw_data
		(provider_id, athlete_id, provider_activity_id, start_time, elapsed_time, iana_timezone, utc_offset, data, detailed_activity_uri)
	VALUES
		($1, $2, $3, $4, $5, $6, $7, $8, $9)
	ON CONFLICT
		(provider_id, athlete_id, provider_activity_id)
	DO UPDATE SET
		start_time = $4,
		elapsed_time = $5,
		iana_timezone = $6,
		utc_offset = $7,
		data = $8,
		detailed_activity_uri = $9
	RETURNING id
	`

	var id uuid.UUID
	err := s.db.QueryRowContext(ctx, query,
		arg.ProviderID,
		arg.AthleteID,
		arg.ProviderActivityID,
		arg.StartTime,
		arg.ElapsedTime,
		arg.IanaTimezone,
		arg.UTCOffset,
		arg.Data,
		arg.DetailedActivityURI,
	).Scan(&id)
	if err != nil {
		return uuid.Nil, err
	}

	return id, nil
}

// GetAthleteVolume retrieves volume data for an athlete by provider, frequency, sports, and time range.
func (s *store) GetAthleteVolume(ctx context.Context, params vo2.GetAthleteVolumeParams) (map[stride.Sport][]*vo2.AthleteVolumeData, error) {
	sports := make([]string, len(params.Sports))
	for i, sport := range params.Sports {
		sports[i] = strings.ToLower(string(sport))
	}

	queryParams := models.GetAthleteVolumeParams{
		Sports:       sports,
		Frequency:    params.Frequency,
		StartDate:    params.StartDate,
		AthleteID:    params.AthleteID,
		ProviderSlug: params.ProviderSlug,
	}

	res, err := s.q.GetAthleteVolume(ctx, queryParams)
	if err != nil {
		return nil, err
	}

	volumeData := make(map[stride.Sport][]*vo2.AthleteVolumeData, len(params.Sports))
	for _, sport := range params.Sports {
		volumeData[sport] = make([]*vo2.AthleteVolumeData, 0)
	}

	for _, r := range res {
		sport := stride.Sport(r.Sport)
		entry := &vo2.AthleteVolumeData{
			Period:                   r.Period,
			ActivityCount:            r.ActivityCount,
			TotalDistanceMeters:      r.TotalDistanceMeters,
			TotalElapsedTimeSeconds:  r.TotalElapsedTimeSeconds,
			TotalMovingTimeSeconds:   r.TotalMovingTimeSeconds,
			TotalElevationGainMeters: r.TotalElevationGainMeters,
			Longest: vo2.ActivityTotals{
				ElapsedTimeSeconds:  r.LongestElapsedTimeSeconds,
				MovingTimeSeconds:   r.LongestMovingTimeSeconds,
				DistanceMeters:      r.LongestDistanceMeters,
				ElevationGainMeters: r.LongestElevationGainMeters,
			},
		}

		if r.HrZoneTotals != "" && r.HrZoneTotals != "{}" {
			var zoneTotals map[int]int
			if err := json.Unmarshal([]byte(r.HrZoneTotals), &zoneTotals); err == nil {
				entry.HrZoneDistribution = zoneTotals
			}
		}

		volumeData[sport] = append(volumeData[sport], entry)
	}

	return volumeData, nil
}

func (s *store) GetAthleteYTDVolume(ctx context.Context, params vo2.GetAthleteYTDVolumeParams) (*vo2.AthleteTotalRunningVolume, error) {
	queryParams := models.GetAthleteRunningYTDVolumeParams{
		AthleteID:    params.AthleteID,
		ProviderSlug: params.ProviderSlug,
	}

	res, err := s.q.GetAthleteRunningYTDVolume(ctx, queryParams)
	if err != nil {
		return nil, err
	}

	entry := &vo2.AthleteTotalRunningVolume{
		TotalDistanceMeters:      res.TotalDistanceMeters,
		TotalMovingTimeSeconds:   res.TotalMovingTimeSeconds,
		TotalElevationGainMeters: res.TotalElevationGainMeters,
	}

	return entry, nil
}
