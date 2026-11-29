ALTER TABLE vo2.providers ADD COLUMN priority INT NOT NULL DEFAULT 0;

INSERT INTO vo2.providers ("name", slug, connection_type, "description", priority)
VALUES
    ('Garmin', 'garmin', 'api_key', 'Garmin Connect - Personal API', 100)
ON CONFLICT (slug)
DO UPDATE SET
    "name" = EXCLUDED."name",
    connection_type = EXCLUDED.connection_type,
    "description" = EXCLUDED."description",
    priority = EXCLUDED.priority;

UPDATE vo2.providers SET priority = 50 WHERE slug = 'strava';

ALTER TABLE vo2.activities_endurance
    ADD COLUMN primary_provider_id INT,
    ADD COLUMN is_manual BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE vo2.activities_endurance SET primary_provider_id = provider_id;

UPDATE vo2.activities_endurance a
SET is_manual = COALESCE((r.data->>'manual')::boolean, FALSE)
FROM vo2.provider_activity_raw_data r
WHERE r.id = a.provider_raw_activity_id
    AND r.provider_id = a.provider_id;

ALTER TABLE vo2.activities_endurance
    ALTER COLUMN primary_provider_id SET NOT NULL,
    ADD CONSTRAINT activities_endurance_primary_provider_id_fkey
        FOREIGN KEY (primary_provider_id) REFERENCES vo2.providers (id);

ALTER TABLE vo2.provider_activity_raw_data
    ADD COLUMN activity_endurance_id UUID,
    ADD COLUMN is_primary BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CONSTRAINT provider_activity_raw_data_activity_endurance_id_fkey
        FOREIGN KEY (activity_endurance_id) REFERENCES vo2.activities_endurance (id) ON DELETE SET NULL,
    ADD CONSTRAINT provider_activity_raw_data_primary_requires_activity
        CHECK (NOT is_primary OR activity_endurance_id IS NOT NULL);

UPDATE vo2.provider_activity_raw_data r
SET activity_endurance_id = a.id,
    is_primary = TRUE
FROM vo2.activities_endurance a
WHERE a.provider_id = r.provider_id
    AND a.athlete_id = r.athlete_id
    AND a.provider_raw_activity_id = r.id;

CREATE UNIQUE INDEX idx_provider_activity_raw_data_primary
    ON vo2.provider_activity_raw_data (activity_endurance_id)
    WHERE is_primary;

CREATE INDEX idx_provider_activity_raw_data_activity_endurance_id
    ON vo2.provider_activity_raw_data (activity_endurance_id);

CREATE INDEX idx_activities_endurance_athlete_start_time
    ON vo2.activities_endurance (athlete_id, start_time);

ALTER TABLE vo2.activities_endurance
    DROP CONSTRAINT IF EXISTS activities_endurance_provider_id_athlete_id_provider_raw_activity_id_key,
    DROP COLUMN provider_raw_activity_id,
    DROP COLUMN provider_id;
