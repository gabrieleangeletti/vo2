CREATE TABLE vo2.athlete_provider_accounts (
    athlete_id UUID NOT NULL,
    provider_id INT NOT NULL,
    external_id VARCHAR(255),

    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP,
    deleted_at TIMESTAMP,

    PRIMARY KEY (athlete_id, provider_id),
    UNIQUE (provider_id, external_id),

    FOREIGN KEY (athlete_id) REFERENCES vo2.athletes (id),
    FOREIGN KEY (provider_id) REFERENCES vo2.providers (id)
);

CREATE TRIGGER set_athlete_provider_accounts_updated_time BEFORE
UPDATE
    ON vo2.athlete_provider_accounts FOR EACH ROW EXECUTE PROCEDURE vo2.set_updated_at_timestamp();

INSERT INTO vo2.athlete_provider_accounts (athlete_id, provider_id, external_id)
SELECT a.id, u.provider_id, u.user_external_id
FROM vo2.athletes a
JOIN vo2.users u ON u.id = a.user_id
ON CONFLICT DO NOTHING;

ALTER TABLE vo2.provider_oauth2_credentials ADD COLUMN athlete_id UUID;

UPDATE vo2.provider_oauth2_credentials c
SET athlete_id = a.id
FROM vo2.athletes a
WHERE a.user_id = c.user_id;

DELETE FROM vo2.provider_oauth2_credentials WHERE athlete_id IS NULL;

ALTER TABLE vo2.provider_oauth2_credentials
    ALTER COLUMN athlete_id SET NOT NULL,
    ADD CONSTRAINT provider_oauth2_credentials_athlete_id_fkey
        FOREIGN KEY (athlete_id) REFERENCES vo2.athletes (id),
    ADD CONSTRAINT provider_oauth2_credentials_provider_id_athlete_id_key
        UNIQUE (provider_id, athlete_id),
    DROP CONSTRAINT IF EXISTS provider_oauth2_credentials_provider_id_user_id_key,
    DROP COLUMN user_id;

ALTER TABLE vo2.athletes DROP COLUMN user_id;

DROP TABLE vo2.users;
