package activity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/sqlc-dev/pqtype"

	"github.com/gabrieleangeletti/stride"
	"github.com/gabrieleangeletti/stride/garmin"
	"github.com/gabrieleangeletti/stride/strava"
	"github.com/gabrieleangeletti/vo2/database"
	"github.com/gabrieleangeletti/vo2/internal/generated/models"
	"github.com/gabrieleangeletti/vo2/provider"
)

var (
	ErrNoGPXFile = errors.New("activity has no GPX file")
)

type ProviderActivityRawData struct {
	ID                  uuid.UUID       `json:"id" db:"id"`
	ProviderID          int             `json:"providerId" db:"provider_id"`
	AthleteID           uuid.UUID       `json:"athleteId" db:"athlete_id"`
	ProviderActivityID  string          `json:"providerActivityId" db:"provider_activity_id"`
	StartTime           time.Time       `json:"startTime" db:"start_time"`
	ElapsedTime         int             `json:"elapsedTime" db:"elapsed_time"`
	IanaTimezone        sql.NullString  `json:"ianaTimezone" db:"iana_timezone"`
	UTCOffset           sql.NullInt32   `json:"utcOffset" db:"utc_offset"`
	Data                json.RawMessage `json:"data" db:"data"`
	DetailedActivityURI sql.NullString  `json:"detailedActivityUri" db:"detailed_activity_uri"`
	ActivityEnduranceID uuid.NullUUID   `json:"activityEnduranceId" db:"activity_endurance_id"`
	IsPrimary           bool            `json:"isPrimary" db:"is_primary"`
	FitFileURI          string          `json:"-" db:"-"`
	GpxFileURI          string          `json:"-" db:"-"`
	CreatedAt           time.Time       `json:"createdAt" db:"created_at"`
	UpdatedAt           sql.NullTime    `json:"updatedAt" db:"updated_at"`
	DeletedAt           sql.NullTime    `json:"deletedAt" db:"deleted_at"`
}

func (a *ProviderActivityRawData) ToEnduranceActivity(prov stride.Provider) (*EnduranceActivity, error) {
	switch prov {
	case "strava":
		var act strava.ActivityDetailed
		err := json.Unmarshal(a.Data, &act)
		if err != nil {
			return nil, err
		}

		isEndurance, err := act.IsEnduranceActivity()
		if err != nil {
			return nil, err
		}

		if !isEndurance {
			return nil, stride.ErrActivityIsNotEndurance
		}

		sport, err := act.Sport()
		if err != nil {
			return nil, err
		}

		var utcOffset *int32
		if a.UTCOffset.Valid {
			utcOffset = &a.UTCOffset.Int32
		}

		var elevGain *int32
		if act.TotalElevationGain > 0 {
			gain := int32(act.TotalElevationGain)
			elevGain = &gain
		}

		enduranceActivity := &EnduranceActivity{
			ProviderID:   a.ProviderID,
			AthleteID:    a.AthleteID,
			Name:         act.Name,
			Description:  act.Description,
			Sport:        sport,
			StartTime:    a.StartTime,
			EndTime:      a.StartTime.Add(time.Duration(a.ElapsedTime) * time.Second),
			IanaTimezone: a.IanaTimezone.String,
			UTCOffset:    utcOffset,
			ElapsedTime:  act.ElapsedTime,
			MovingTime:   act.MovingTime,
			Distance:     int(act.Distance),
			AvgSpeed:     act.AverageSpeed,
			ElevGain:     elevGain,
			IsManual:     act.Manual,
			FitFileURI:   a.FitFileURI,
			GpxFileURI:   a.GpxFileURI,
		}

		summaryPolyline := act.SummaryPolyline()
		if summaryPolyline != "" {
			enduranceActivity.SummaryPolyline = summaryPolyline

			wkt, err := stride.PolylineToWKT(summaryPolyline)
			if err != nil {
				return nil, err
			}

			enduranceActivity.SummaryRoute = wkt
		}

		return enduranceActivity, nil
	case "garmin":
		var act garmin.ActivityDetail
		err := json.Unmarshal(a.Data, &act)
		if err != nil {
			return nil, err
		}

		isEndurance, err := act.IsEnduranceActivity()
		if err != nil {
			return nil, err
		}

		if !isEndurance {
			return nil, stride.ErrActivityIsNotEndurance
		}

		sport, err := act.Sport()
		if err != nil {
			return nil, err
		}

		summary := act.Summary

		var utcOffset *int32
		if a.UTCOffset.Valid {
			utcOffset = &a.UTCOffset.Int32
		} else if local, gmt := summary.StartTimeLocal.Time(), summary.StartTimeGMT.Time(); !local.IsZero() && !gmt.IsZero() {
			offset := int32(local.Sub(gmt).Seconds())
			utcOffset = &offset
		}

		var elevGain *int32
		if summary.ElevationGain > 0 {
			gain := int32(summary.ElevationGain)
			elevGain = &gain
		}

		var elevLoss *int32
		if summary.ElevationLoss > 0 {
			loss := int32(summary.ElevationLoss)
			elevLoss = &loss
		}

		elapsedTime := int(summary.ElapsedDuration)

		return &EnduranceActivity{
			ProviderID:   a.ProviderID,
			AthleteID:    a.AthleteID,
			Name:         act.ActivityName,
			Description:  act.Description,
			Sport:        sport,
			StartTime:    a.StartTime,
			EndTime:      a.StartTime.Add(time.Duration(elapsedTime) * time.Second),
			IanaTimezone: a.IanaTimezone.String,
			UTCOffset:    utcOffset,
			ElapsedTime:  elapsedTime,
			MovingTime:   int(summary.MovingDuration),
			Distance:     int(summary.Distance),
			AvgSpeed:     summary.AverageSpeed,
			ElevGain:     elevGain,
			ElevLoss:     elevLoss,
			AvgHR:        int16(summary.AverageHR),
			MaxHR:        int16(summary.MaxHR),
			FitFileURI:   a.FitFileURI,
			GpxFileURI:   a.GpxFileURI,
		}, nil
	default:
		return nil, fmt.Errorf("%w: %d", provider.ErrUnsupportedProvider, a.ProviderID)
	}
}

func (a *ProviderActivityRawData) Save(ctx context.Context, db *sqlx.DB) error {
	_, err := db.ExecContext(ctx, `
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
	`,
		a.ProviderID, a.AthleteID, a.ProviderActivityID, a.StartTime, a.ElapsedTime, a.IanaTimezone, a.UTCOffset, a.Data, a.DetailedActivityURI,
	)
	if err != nil {
		return err
	}

	return nil
}

func NewProviderActivityRawData(a models.Vo2ProviderActivityRawDatum) *ProviderActivityRawData {
	return &ProviderActivityRawData{
		ID:                  a.ID,
		ProviderID:          int(a.ProviderID),
		AthleteID:           a.AthleteID,
		ProviderActivityID:  a.ProviderActivityID,
		StartTime:           a.StartTime,
		ElapsedTime:         int(a.ElapsedTime),
		IanaTimezone:        a.IanaTimezone,
		UTCOffset:           a.UtcOffset,
		Data:                a.Data,
		DetailedActivityURI: a.DetailedActivityUri,
		ActivityEnduranceID: a.ActivityEnduranceID,
		IsPrimary:           a.IsPrimary,
	}
}

func GetProviderActivityRawData(ctx context.Context, db *sqlx.DB, providerID int, athleteID uuid.UUID) ([]*ProviderActivityRawData, error) {
	var data []*ProviderActivityRawData

	err := db.SelectContext(ctx, &data, `
	SELECT * FROM vo2.provider_activity_raw_data
	WHERE provider_id = $1 AND athlete_id = $2
	ORDER BY start_time DESC
	`, providerID, athleteID)
	if err != nil {
		return nil, err
	}

	return data, nil
}

type EnduranceActivity struct {
	ID                 uuid.UUID       `json:"id"`
	ProviderID         int             `json:"providerId"`
	AthleteID          uuid.UUID       `json:"athleteId"`
	IsManual           bool            `json:"isManual,omitzero"`
	Name               string          `json:"name"`
	Description        string          `json:"description,omitzero"`
	Sport              stride.Sport    `json:"sport"`
	StartTime          time.Time       `json:"startTime"`
	EndTime            time.Time       `json:"endTime"`
	IanaTimezone       string          `json:"ianaTimezone,omitzero"`
	UTCOffset          *int32          `json:"utcOffset,omitempty"`
	ElapsedTime        int             `json:"elapsedTime"`
	MovingTime         int             `json:"movingTime"`
	Distance           int             `json:"distance"`
	ElevGain           *int32          `json:"elevGain"`
	ElevLoss           *int32          `json:"elevLoss"`
	AvgSpeed           float64         `json:"avgSpeed"`
	AvgHR              int16           `json:"avgHR,omitzero"`
	MaxHR              int16           `json:"maxHR,omitzero"`
	SummaryPolyline    string          `json:"summaryPolyline,omitzero"`
	SummaryRoute       string          `json:"summaryRoute,omitzero"`
	GpxFileURI         string          `json:"gpxFileURI,omitzero"`
	FitFileURI         string          `json:"fitFileURI,omitzero"`
	HrZoneDistribution json.RawMessage `json:"hrZoneDistribution,omitempty"`
	CreatedAt          time.Time       `json:"createdAt"`
	UpdatedAt          time.Time       `json:"updatedAt,omitzero"`
	DeletedAt          time.Time       `json:"deletedAt,omitzero"`

	Provider  *provider.Data   `json:"provider"`
	Providers []*provider.Data `json:"providers,omitempty"`
	Tags      []*ActivityTag   `json:"tags"`
}

func NewEnduranceActivity(a models.Vo2ActivitiesEndurance) *EnduranceActivity {
	var utcOffset *int32
	if a.UtcOffset.Valid {
		utcOffset = &a.UtcOffset.Int32
	}

	var elevationGain *int32
	if a.ElevGain.Valid {
		elevationGain = &a.ElevGain.Int32
	}

	var elevationLoss *int32
	if a.ElevLoss.Valid {
		elevationLoss = &a.ElevLoss.Int32
	}

	var summaryRoute string
	switch route := a.SummaryRoute.(type) {
	case string:
		summaryRoute = route
	case []byte:
		summaryRoute = string(route)
	}

	var hrZoneDistribution json.RawMessage
	if a.HrZoneDistribution.Valid {
		hrZoneDistribution = a.HrZoneDistribution.RawMessage
	}

	return &EnduranceActivity{
		ID:                 a.ID,
		ProviderID:         int(a.PrimaryProviderID),
		AthleteID:          a.AthleteID,
		IsManual:           a.IsManual,
		Name:               a.Name,
		Description:        a.Description.String,
		Sport:              stride.Sport(a.Sport),
		StartTime:          a.StartTime,
		EndTime:            a.EndTime,
		IanaTimezone:       a.IanaTimezone.String,
		UTCOffset:          utcOffset,
		ElapsedTime:        int(a.ElapsedTime),
		MovingTime:         int(a.MovingTime),
		Distance:           int(a.Distance),
		ElevGain:           elevationGain,
		ElevLoss:           elevationLoss,
		AvgSpeed:           a.AvgSpeed,
		AvgHR:              int16(a.AvgHr.Int32),
		MaxHR:              int16(a.MaxHr.Int32),
		SummaryPolyline:    a.SummaryPolyline.String,
		SummaryRoute:       summaryRoute,
		GpxFileURI:         a.GpxFileUri.String,
		FitFileURI:         a.FitFileUri.String,
		HrZoneDistribution: hrZoneDistribution,
	}
}

// ExtractActivityTags extracts hashtags from the activity description.
func (a *EnduranceActivity) ExtractActivityTags() []*ActivityTag {
	if a == nil || a.Description == "" {
		return nil
	}

	var tags []*ActivityTag

	re := regexp.MustCompile(`#[\p{L}\d_=.-]+`)
	hashTags := re.FindAllString(a.Description, -1)

	for _, hashTag := range hashTags {
		tags = append(tags, &ActivityTag{Name: hashTag[1:]})
	}

	return tags
}

func (a *EnduranceActivity) ApplyTreadmillOverrides(tags []*ActivityTag) {
	tagMap := make(map[string]string, len(tags))
	for _, t := range tags {
		parts := strings.SplitN(t.Name, "=", 2)
		if len(parts) == 2 {
			tagMap[parts[0]] = parts[1]
		}
	}

	if tagMap["type"] != "treadmill" {
		return
	}

	paceStr, hasPace := tagMap["pace"]
	inclinationStr, hasInclination := tagMap["inclination"]
	if !hasPace || !hasInclination {
		return
	}

	paceSeconds, err := parsePace(paceStr)
	if err != nil || paceSeconds <= 0 {
		return
	}

	inclination, err := strconv.ParseFloat(inclinationStr, 64)
	if err != nil {
		return
	}

	avgSpeed := 1000.0 / paceSeconds
	distance := avgSpeed * float64(a.MovingTime)
	elevGain := int32(math.Round(distance * (inclination / 100.0)))

	a.AvgSpeed = avgSpeed
	a.Distance = int(math.Round(distance))
	a.ElevGain = &elevGain
}

func parsePace(s string) (float64, error) {
	re := regexp.MustCompile(`^(\d+)m(\d+)s$`)
	matches := re.FindStringSubmatch(s)
	if matches == nil {
		return 0, fmt.Errorf("invalid pace format: %s", s)
	}

	minutes, err := strconv.Atoi(matches[1])
	if err != nil {
		return 0, err
	}

	seconds, err := strconv.Atoi(matches[2])
	if err != nil {
		return 0, err
	}

	return float64(minutes*60 + seconds), nil
}

// ToUpsertParams converts the domain model to sqlc UpsertActivityEndurance parameters
func (a *EnduranceActivity) ToUpsertParams() models.UpsertActivityEnduranceParams {
	var hrZoneDist pqtype.NullRawMessage
	if len(a.HrZoneDistribution) > 0 {
		hrZoneDist = pqtype.NullRawMessage{
			RawMessage: a.HrZoneDistribution,
			Valid:      true,
		}
	}

	return models.UpsertActivityEnduranceParams{
		ID:                 a.ID,
		PrimaryProviderID:  int32(a.ProviderID),
		AthleteID:          a.AthleteID,
		Name:               a.Name,
		Description:        sql.NullString{String: a.Description, Valid: true},
		Sport:              string(a.Sport),
		StartTime:          a.StartTime,
		EndTime:            a.EndTime,
		IanaTimezone:       sql.NullString{String: a.IanaTimezone, Valid: true},
		UtcOffset:          database.ToNullInt32FromPtr(a.UTCOffset),
		ElapsedTime:        int32(a.ElapsedTime),
		MovingTime:         int32(a.MovingTime),
		Distance:           int32(a.Distance),
		ElevGain:           database.ToNullInt32FromPtr(a.ElevGain),
		ElevLoss:           database.ToNullInt32FromPtr(a.ElevLoss),
		AvgSpeed:           a.AvgSpeed,
		AvgHr:              sql.NullInt32{Int32: int32(a.AvgHR), Valid: true},
		MaxHr:              sql.NullInt32{Int32: int32(a.MaxHR), Valid: true},
		SummaryPolyline:    sql.NullString{String: a.SummaryPolyline, Valid: true},
		SummaryRoute:       a.SummaryRoute,
		GpxFileUri:         sql.NullString{String: a.GpxFileURI, Valid: true},
		FitFileUri:         sql.NullString{String: a.FitFileURI, Valid: true},
		HrZoneDistribution: hrZoneDist,
		IsManual:           a.IsManual,
	}
}

type ThresholdAnalysis struct {
	ID                  int             `json:"id"`
	ActivityEnduranceID uuid.UUID       `json:"activity_endurance_id"`
	TimeAtLt1Threshold  int32           `json:"time_at_lt1_threshold"`
	TimeAtLt2Threshold  int32           `json:"time_at_lt2_threshold"`
	RawAnalysis         json.RawMessage `json:"raw_analysis"`
	CreatedAt           time.Time       `json:"createdAt"`
	UpdatedAt           time.Time       `json:"updatedAt,omitzero"`
	DeletedAt           time.Time       `json:"deletedAt,omitzero"`
}

func (a *ThresholdAnalysis) ToUpsertParams() models.UpsertActivityThresholdAnalysisParams {
	return models.UpsertActivityThresholdAnalysisParams{
		ActivityEnduranceID: a.ActivityEnduranceID,
		TimeAtLt1Threshold:  a.TimeAtLt1Threshold,
		TimeAtLt2Threshold:  a.TimeAtLt2Threshold,
		RawAnalysis:         a.RawAnalysis,
	}
}

func NewActivityThresholdAnalysis(a models.Vo2ActivitiesThresholdAnalysis) *ThresholdAnalysis {
	return &ThresholdAnalysis{
		ID:                  int(a.ID),
		ActivityEnduranceID: a.ActivityEnduranceID,
		TimeAtLt1Threshold:  a.TimeAtLt1Threshold,
		TimeAtLt2Threshold:  a.TimeAtLt2Threshold,
		RawAnalysis:         a.RawAnalysis,
	}
}
