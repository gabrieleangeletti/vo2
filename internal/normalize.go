package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/gabrieleangeletti/stride"
	"github.com/gabrieleangeletti/stride/garmin"
	"github.com/gabrieleangeletti/stride/strava"
	"github.com/gabrieleangeletti/vo2/activity"
	"github.com/gabrieleangeletti/vo2/provider"
	"github.com/gabrieleangeletti/vo2/store"
)

func NormalizeActivity(ctx context.Context, db *sqlx.DB, st store.Store, prov *provider.Provider, raw *activity.ProviderActivityRawData) (*activity.EnduranceActivity, error) {
	switch prov.Slug {
	case "strava":
		return normalizeStravaActivity(ctx, db, st, prov, raw)
	case "garmin":
		return normalizeGarminActivity(ctx, st, raw)
	default:
		return nil, fmt.Errorf("%w: %s", provider.ErrUnsupportedProvider, prov.Slug)
	}
}

func normalizeStravaActivity(ctx context.Context, db *sqlx.DB, st store.Store, prov *provider.Provider, raw *activity.ProviderActivityRawData) (*activity.EnduranceActivity, error) {
	var detailedActivity strava.ActivityDetailed
	if err := json.Unmarshal(raw.Data, &detailedActivity); err != nil {
		return nil, err
	}

	streams := &strava.ActivityStream{}

	if raw.DetailedActivityURI.Valid {
		if err := st.GetActivityRawTimeseries(ctx, raw, streams); err != nil {
			return nil, err
		}
	} else {
		driver := NewStravaDriver()

		credentials, err := EnsureValidCredentials(ctx, db, driver, prov, raw.AthleteID)
		if err != nil {
			return nil, err
		}

		client := driver.NewClient(credentials.AccessToken)

		streams, err = client.GetActivityStreams(detailedActivity.ID)
		if err != nil {
			return nil, err
		}

		if streams == nil {
			streams = &strava.ActivityStream{}
		}

		if err := st.UploadRawActivityDetails(ctx, stride.ProviderStrava, raw, streams); err != nil {
			return nil, err
		}
	}

	return storeActivity(ctx, st, stride.ProviderStrava, raw, detailedActivity, streams)
}

func normalizeGarminActivity(ctx context.Context, st store.Store, raw *activity.ProviderActivityRawData) (*activity.EnduranceActivity, error) {
	var detailedActivity garmin.ActivityDetail
	if err := json.Unmarshal(raw.Data, &detailedActivity); err != nil {
		return nil, err
	}

	timeseries := garminActivityTimeseries{}

	if raw.DetailedActivityURI.Valid {
		if err := st.GetActivityRawTimeseries(ctx, raw, &timeseries); err != nil {
			return nil, err
		}
	} else {
		client := NewGarminDriver().NewClient()

		filename, fileData, err := client.GetActivityFile(ctx, detailedActivity.ActivityID)
		if err != nil {
			return nil, err
		}

		uri, err := st.UploadActivityFile(ctx, stride.ProviderGarmin, raw.ID, filepath.Base(filename), fileData)
		if err != nil {
			return nil, err
		}

		switch strings.ToLower(filepath.Ext(filename)) {
		case ".fit":
			raw.FitFileURI = uri
		case ".gpx":
			raw.GpxFileURI = uri
		}

		parsed, err := parseGarminActivityTimeseries(filename, fileData)
		if err != nil {
			return nil, err
		}

		timeseries.ActivityTimeseries = *parsed

		if err := st.UploadRawActivityDetails(ctx, stride.ProviderGarmin, raw, timeseries); err != nil {
			return nil, err
		}
	}

	return storeActivity(ctx, st, stride.ProviderGarmin, raw, detailedActivity, timeseries)
}

func storeActivity(ctx context.Context, st store.Store, prov stride.Provider, raw *activity.ProviderActivityRawData, rawAct stride.ActivityConvertible, ts stride.ActivityTimeseriesConvertible) (*activity.EnduranceActivity, error) {
	act, err := st.StoreActivityEndurance(ctx, prov, raw, rawAct, ts)
	if err != nil {
		return nil, err
	}

	if act != nil && len(act.Tags) > 0 {
		if err := st.UpsertTagsAndLinkActivity(ctx, act, act.Tags); err != nil {
			return nil, err
		}
	}

	return act, nil
}
