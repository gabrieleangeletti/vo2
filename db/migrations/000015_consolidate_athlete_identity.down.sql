CREATE TABLE vo2.users (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    provider_id INT NOT NULL,
    user_external_id VARCHAR(255) NOT NULL,

    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP,
    deleted_at TIMESTAMP,

    UNIQUE(provider_id, user_external_id)
);

CREATE TRIGGER set_users_updated_time BEFORE
UPDATE
    ON vo2.users FOR EACH ROW EXECUTE PROCEDURE vo2.set_updated_at_timestamp();

INSERT INTO vo2.users (provider_id, user_external_id)
SELECT provider_id, external_id
FROM vo2.athlete_provider_accounts
WHERE external_id IS NOT NULL
ON CONFLICT DO NOTHING;

INSERT INTO vo2.users (provider_id, user_external_id)
SELECT provider_id, 'athlete:' || athlete_id::text
FROM vo2.athlete_provider_accounts
WHERE external_id IS NULL
ON CONFLICT DO NOTHING;

ALTER TABLE vo2.athletes ADD COLUMN user_id UUID;

UPDATE vo2.athletes a
SET user_id = u.id
FROM vo2.athlete_provider_accounts apa
JOIN vo2.users u
    ON u.provider_id = apa.provider_id
    AND u.user_external_id = COALESCE(apa.external_id, 'athlete:' || apa.athlete_id::text)
WHERE apa.athlete_id = a.id;

ALTER TABLE vo2.provider_oauth2_credentials ADD COLUMN user_id UUID;

UPDATE vo2.provider_oauth2_credentials c
SET user_id = a.user_id
FROM vo2.athletes a
WHERE a.id = c.athlete_id;

ALTER TABLE vo2.provider_oauth2_credentials
    ALTER COLUMN user_id SET NOT NULL,
    ADD CONSTRAINT provider_oauth2_credentials_user_id_fkey
        FOREIGN KEY (user_id) REFERENCES vo2.users (id),
    ADD CONSTRAINT provider_oauth2_credentials_provider_id_user_id_key
        UNIQUE (provider_id, user_id),
    DROP CONSTRAINT IF EXISTS provider_oauth2_credentials_provider_id_athlete_id_key,
    DROP CONSTRAINT IF EXISTS provider_oauth2_credentials_athlete_id_fkey,
    DROP COLUMN athlete_id;

ALTER TABLE vo2.athletes
    ALTER COLUMN user_id SET NOT NULL,
    ADD CONSTRAINT athletes_user_id_fkey FOREIGN KEY (user_id) REFERENCES vo2.users (id);

CREATE INDEX idx_athletes_user_id ON vo2.athletes(user_id);

DROP TABLE vo2.athlete_provider_accounts;
