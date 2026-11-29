ALTER TABLE vo2.activities_endurance
    ADD COLUMN provider_id INT,
    ADD COLUMN provider_raw_activity_id UUID;

UPDATE vo2.activities_endurance a
SET provider_id = r.provider_id,
    provider_raw_activity_id = r.id
FROM vo2.provider_activity_raw_data r
WHERE r.activity_endurance_id = a.id
    AND r.is_primary;

DELETE FROM vo2.activities_endurance
WHERE provider_id IS NULL OR provider_raw_activity_id IS NULL;

ALTER TABLE vo2.activities_endurance
    ALTER COLUMN provider_id SET NOT NULL,
    ALTER COLUMN provider_raw_activity_id SET NOT NULL,
    ADD CONSTRAINT activities_endurance_provider_id_athlete_id_provider_raw_activity_id_key
        UNIQUE (provider_id, athlete_id, provider_raw_activity_id),
    ADD CONSTRAINT activities_endurance_provider_id_fkey
        FOREIGN KEY (provider_id) REFERENCES vo2.providers (id),
    ADD CONSTRAINT activities_endurance_provider_raw_activity_id_fkey
        FOREIGN KEY (provider_raw_activity_id) REFERENCES vo2.provider_activity_raw_data (id);

DROP INDEX IF EXISTS vo2.idx_activities_endurance_athlete_start_time;
DROP INDEX IF EXISTS vo2.idx_provider_activity_raw_data_activity_endurance_id;
DROP INDEX IF EXISTS vo2.idx_provider_activity_raw_data_primary;

ALTER TABLE vo2.provider_activity_raw_data
    DROP CONSTRAINT IF EXISTS provider_activity_raw_data_activity_endurance_id_fkey,
    DROP CONSTRAINT IF EXISTS provider_activity_raw_data_primary_requires_activity,
    DROP COLUMN activity_endurance_id,
    DROP COLUMN is_primary;

ALTER TABLE vo2.activities_endurance
    DROP CONSTRAINT IF EXISTS activities_endurance_primary_provider_id_fkey,
    DROP COLUMN is_manual,
    DROP COLUMN primary_provider_id;

ALTER TABLE vo2.providers DROP COLUMN priority;
