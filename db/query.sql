-- name: UpsertActivityEndurance :one
INSERT INTO vo2.activities_endurance
	(id, primary_provider_id, athlete_id, name, description, sport, start_time, end_time, iana_timezone, utc_offset, elapsed_time, moving_time, distance, elev_gain, elev_loss, avg_speed, avg_hr, max_hr, summary_polyline, summary_route, gpx_file_uri, fit_file_uri, hr_zone_distribution, is_manual)
VALUES
	(
		@id,
    	@primary_provider_id,
    	@athlete_id,
    	@name,
    	@description,
    	@sport,
    	@start_time,
    	@end_time,
    	@iana_timezone,
    	@utc_offset,
    	@elapsed_time,
    	@moving_time,
    	@distance,
    	@elev_gain,
    	@elev_loss,
    	@avg_speed,
    	@avg_hr,
    	@max_hr,
    	@summary_polyline,
    	NULLIF(@summary_route, ''),
    	@gpx_file_uri,
    	@fit_file_uri,
    	@hr_zone_distribution,
    	@is_manual
)
ON CONFLICT
	(id)
DO UPDATE SET
	primary_provider_id = @primary_provider_id,
	name = @name,
	description = @description,
	sport = @sport,
	start_time = @start_time,
	end_time = @end_time,
	iana_timezone = @iana_timezone,
	utc_offset = @utc_offset,
	elapsed_time = @elapsed_time,
	moving_time = @moving_time,
	distance = @distance,
	elev_gain = @elev_gain,
	elev_loss = @elev_loss,
	avg_speed = @avg_speed,
	avg_hr = @avg_hr,
	max_hr = @max_hr,
	summary_polyline = @summary_polyline,
	summary_route = NULLIF(@summary_route, ''),
	gpx_file_uri = @gpx_file_uri,
	fit_file_uri = @fit_file_uri,
	hr_zone_distribution = @hr_zone_distribution,
	is_manual = @is_manual
RETURNING *;

-- name: UpsertActivityThresholdAnalysis :one
INSERT INTO vo2.activities_threshold_analysis (
	activity_endurance_id,
	time_at_lt1_threshold,
	time_at_lt2_threshold,
	raw_analysis
)
VALUES (
	@activity_endurance_id,
	@time_at_lt1_threshold,
	@time_at_lt2_threshold,
	@raw_analysis
)
ON CONFLICT
	(activity_endurance_id)
DO UPDATE SET
	time_at_lt1_threshold = @time_at_lt1_threshold,
	time_at_lt2_threshold = @time_at_lt2_threshold,
	raw_analysis = @raw_analysis
RETURNING *;

-- name: GetProviderActivityRaw :one
SELECT
    *
FROM vo2.provider_activity_raw_data
WHERE
    id = $1;

-- name: GetAthleteCurrentMeasurements :one
SELECT
    *
FROM
    vo2.athlete_current_measurements
WHERE
    athlete_id = @athlete_id;

-- name: GetActivityEndurance :one
SELECT
	a.*
FROM vo2.activities_endurance a
WHERE
    a.id = $1;

-- name: ListAthleteActivitiesEndurance :many
SELECT
	a.*
FROM vo2.activities_endurance a
WHERE
	a.athlete_id = sqlc.arg(athlete_id) AND
	(
		sqlc.arg(provider_id)::int = 0 OR
		EXISTS (
			SELECT 1
			FROM vo2.provider_activity_raw_data r
			WHERE
				r.activity_endurance_id = a.id AND
				r.provider_id = sqlc.arg(provider_id)
		)
	)
ORDER BY
    a.start_time DESC;

-- name: ListActivitiesEnduranceById :many
SELECT
	*
FROM vo2.activities_endurance
WHERE
    id = ANY(@ids::uuid[]);

-- name: ListActivitiesEnduranceByTag :many
SELECT
	a.*
FROM vo2.activities_endurance a
JOIN vo2.activities_endurance_tags at ON at.activity_id = a.id
JOIN vo2.activity_tags t ON at.tag_id = t.id
WHERE
	a.athlete_id = sqlc.arg(athlete_id) AND
	lower(t.name) = lower(sqlc.arg(tag)) AND
	(
		sqlc.arg(provider_id)::int = 0 OR
		EXISTS (
			SELECT 1
			FROM vo2.provider_activity_raw_data r
			WHERE
				r.activity_endurance_id = a.id AND
				r.provider_id = sqlc.arg(provider_id)
		)
	)
ORDER BY
    a.start_time DESC;

-- name: GetActivityTags :many
SELECT
    t.*
FROM
vo2.activities_endurance_tags at
JOIN vo2.activity_tags t ON at.tag_id = t.id
WHERE
    at.activity_id = $1;

-- name: UpsertAthlete :one
INSERT INTO vo2.athletes
    (age, height_cm, country, gender, first_name, last_name, display_name, email)
VALUES (
	@age,
	@height_cm,
	@country,
	@gender,
	@first_name,
	@last_name,
	@display_name,
	@email)
ON CONFLICT (email) DO UPDATE SET
	age = @age,
	height_cm = @height_cm,
	country = @country,
	gender = @gender,
	first_name = @first_name,
	last_name = @last_name,
	display_name = @display_name,
	email = @email
RETURNING *;

-- name: GetAthleteByID :one
SELECT
    *
FROM
    vo2.athletes
WHERE
    id = $1;

-- name: GetAthleteRunningYTDVolume :one
SELECT
    COALESCE(SUM(a.distance), 0)::int AS total_distance_meters,
    COALESCE(SUM(a.moving_time), 0)::bigint AS total_moving_time_seconds,
    COALESCE(SUM(a.elev_gain), 0)::int AS total_elevation_gain_meters,
    COUNT(*)::int AS activity_count
FROM vo2.activities_endurance a
WHERE
    a.athlete_id = @athlete_id
    AND (
        @provider_slug::text = '' OR
        EXISTS (
            SELECT 1
            FROM vo2.provider_activity_raw_data r
            JOIN vo2.providers p ON p.id = r.provider_id
            WHERE
                r.activity_endurance_id = a.id AND
                p.slug = @provider_slug
        )
    )
    AND a.start_time >= date_trunc('year', NOW())
    AND lower(a.sport) IN ('running', 'trail-running');

-- name: GetAthleteVolume :many
WITH selected_sports AS (
    SELECT DISTINCT lower(ss.sport) AS sport
    FROM unnest(sqlc.arg(sports)::text[]) AS ss(sport)
),
all_periods AS (
    SELECT generate_series(
        date_trunc(@frequency::text, @start_date::timestamptz),
        date_trunc(@frequency::text, NOW()),
        CASE
            WHEN @frequency::text = 'day' THEN '1 day'
            WHEN @frequency::text = 'week' THEN '1 week'
            ELSE '1 month'
        END::interval
    ) as period_ts
),
period_sports AS (
    SELECT ap.period_ts, ss.sport
    FROM all_periods ap
    CROSS JOIN selected_sports ss
),
period_data AS (
    SELECT
        CASE
            WHEN @frequency::text = 'day' THEN date_trunc('day', a.start_time)
            WHEN @frequency::text = 'week' THEN date_trunc('week', a.start_time)
            ELSE date_trunc('month', a.start_time)
        END as period_ts,
        lower(a.sport) AS sport,
        COUNT(*)::int AS activity_count,
        COALESCE(SUM(a.distance), 0)::int AS total_distance_meters,
        COALESCE(SUM(a.elapsed_time), 0)::bigint AS total_elapsed_time_seconds,
        COALESCE(SUM(a.moving_time), 0)::bigint AS total_moving_time_seconds,
        COALESCE(SUM(a.elev_gain), 0)::int AS total_elevation_gain_meters,

        -- Longest activity metrics (based on elapsed_time)
        MAX(a.elapsed_time)::bigint AS longest_elapsed_time_seconds,
        (array_agg(a.distance ORDER BY a.elapsed_time DESC))[1]::int AS longest_distance_meters,
        (array_agg(a.moving_time ORDER BY a.elapsed_time DESC))[1]::bigint AS longest_moving_time_seconds,
        (array_agg(a.elev_gain ORDER BY a.elapsed_time DESC))[1]::int AS longest_elevation_gain_meters

    FROM vo2.activities_endurance a
    JOIN selected_sports ss ON lower(a.sport) = ss.sport
    WHERE
        a.athlete_id = @athlete_id
        AND a.start_time >= @start_date::timestamptz
        AND (
            @provider_slug::text = '' OR
            EXISTS (
                SELECT 1
                FROM vo2.provider_activity_raw_data r
                JOIN vo2.providers p ON p.id = r.provider_id
                WHERE
                    r.activity_endurance_id = a.id AND
                    p.slug = @provider_slug
            )
        )
    GROUP BY period_ts, lower(a.sport)
),
hr_zone_agg AS (
    SELECT
        period_ts,
        sport,
        CAST(jsonb_object_agg(zone, total_seconds) AS jsonb) AS hr_zone_totals
    FROM (
        SELECT
            CASE
                WHEN @frequency::text = 'day' THEN date_trunc('day', a.start_time)
                WHEN @frequency::text = 'week' THEN date_trunc('week', a.start_time)
                ELSE date_trunc('month', a.start_time)
            END as period_ts,
            lower(a.sport) AS sport,
            z.zone,
            SUM(z.seconds::integer) AS total_seconds
        FROM vo2.activities_endurance a
        JOIN selected_sports ss ON lower(a.sport) = ss.sport
        CROSS JOIN LATERAL jsonb_each_text(a.hr_zone_distribution) AS z(zone, seconds)
        WHERE
            a.athlete_id = @athlete_id
            AND a.start_time >= @start_date::timestamptz
            AND (
                @provider_slug::text = '' OR
                EXISTS (
                    SELECT 1
                    FROM vo2.provider_activity_raw_data r
                    JOIN vo2.providers p ON p.id = r.provider_id
                    WHERE
                        r.activity_endurance_id = a.id AND
                        p.slug = @provider_slug
                )
            )
            AND a.hr_zone_distribution IS NOT NULL
        GROUP BY 
            CASE
                WHEN @frequency::text = 'day' THEN date_trunc('day', a.start_time)
                WHEN @frequency::text = 'week' THEN date_trunc('week', a.start_time)
                ELSE date_trunc('month', a.start_time)
            END,
            lower(a.sport),
            z.zone
    ) zone_sums
    GROUP BY period_ts, sport
)
SELECT
    period_sports.period_ts::date::text as period,
    period_sports.sport,
    COALESCE(period_data.activity_count, 0)::int as activity_count,
    COALESCE(period_data.total_distance_meters, 0)::int as total_distance_meters,
    COALESCE(period_data.total_elapsed_time_seconds, 0)::bigint as total_elapsed_time_seconds,
    COALESCE(period_data.total_moving_time_seconds, 0)::bigint as total_moving_time_seconds,
    COALESCE(period_data.total_elevation_gain_meters, 0)::int as total_elevation_gain_meters,

    -- Longest activity return columns
    COALESCE(period_data.longest_elapsed_time_seconds, 0)::bigint as longest_elapsed_time_seconds,
    COALESCE(period_data.longest_distance_meters, 0)::int as longest_distance_meters,
    COALESCE(period_data.longest_moving_time_seconds, 0)::bigint as longest_moving_time_seconds,
    COALESCE(period_data.longest_elevation_gain_meters, 0)::int as longest_elevation_gain_meters,

    COALESCE(hza.hr_zone_totals, '{}'::jsonb)::text AS hr_zone_totals

FROM period_sports
LEFT JOIN period_data
    ON period_sports.period_ts = period_data.period_ts
    AND period_sports.sport = period_data.sport
LEFT JOIN hr_zone_agg hza
    ON period_sports.period_ts = hza.period_ts
    AND period_sports.sport = hza.sport
ORDER BY period_sports.sport, period_sports.period_ts;

-- name: FindActivityEnduranceCandidates :many
SELECT
	a.id,
	a.sport,
	a.start_time,
	a.elapsed_time,
	a.distance,
	a.is_manual,
	ABS(EXTRACT(EPOCH FROM (a.start_time - sqlc.arg(start_time)::timestamptz)))::int AS time_diff_seconds,
	CAST(
		CASE
			WHEN a.summary_route IS NOT NULL AND sqlc.arg(summary_route)::text <> ''
			THEN postgis.ST_HausdorffDistance(a.summary_route, postgis.ST_GeomFromText(sqlc.arg(summary_route)::text, 4326))
			ELSE -1
		END
	AS double precision) AS route_distance_meters,
	COALESCE((
		SELECT p.priority
		FROM vo2.provider_activity_raw_data pr
		JOIN vo2.providers p ON p.id = pr.provider_id
		WHERE pr.activity_endurance_id = a.id AND pr.is_primary
	), 0)::int AS primary_priority
FROM vo2.activities_endurance a
WHERE
	a.athlete_id = sqlc.arg(athlete_id) AND
	a.sport = ANY(sqlc.arg(sports)::text[]) AND
	a.deleted_at IS NULL AND
	a.start_time BETWEEN
		sqlc.arg(start_time)::timestamptz - make_interval(secs => sqlc.arg(max_time_diff_seconds)::int) AND
		sqlc.arg(start_time)::timestamptz + make_interval(secs => sqlc.arg(max_time_diff_seconds)::int)
ORDER BY time_diff_seconds;

-- name: SetProviderActivitySource :exec
UPDATE vo2.provider_activity_raw_data
SET activity_endurance_id = @activity_endurance_id::uuid,
	is_primary = @is_primary
WHERE id = @id;

-- name: ClearPrimaryProviderActivity :exec
UPDATE vo2.provider_activity_raw_data
SET is_primary = FALSE
WHERE activity_endurance_id = @activity_endurance_id::uuid AND is_primary;

-- name: GetActivityEndurancePrimarySource :one
SELECT
	r.provider_id,
	p.priority
FROM vo2.provider_activity_raw_data r
JOIN vo2.providers p ON p.id = r.provider_id
WHERE r.activity_endurance_id = @activity_endurance_id::uuid AND r.is_primary;

-- name: ListActivityEnduranceProviders :many
SELECT
	r.activity_endurance_id::uuid AS activity_endurance_id,
	p.id,
	p."name",
	p.slug
FROM vo2.provider_activity_raw_data r
JOIN vo2.providers p ON p.id = r.provider_id
WHERE r.activity_endurance_id = ANY(@activity_endurance_ids::uuid[])
ORDER BY p.priority DESC, p.id;

-- name: ListActivityEnduranceSources :many
SELECT
	r.id,
	r.activity_endurance_id::uuid AS activity_endurance_id,
	r.provider_id,
	r.is_primary,
	p.priority
FROM vo2.provider_activity_raw_data r
JOIN vo2.providers p ON p.id = r.provider_id
WHERE r.activity_endurance_id = ANY(@activity_endurance_ids::uuid[])
ORDER BY p.priority DESC, r.created_at ASC, r.id;
