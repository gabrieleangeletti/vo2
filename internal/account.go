package internal

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/gabrieleangeletti/vo2/database"
)

var (
	ErrAthleteProviderAccountNotFound = errors.New("athlete provider account not found")
)

type AthleteProviderAccount struct {
	AthleteID  uuid.UUID      `json:"athleteId" db:"athlete_id"`
	ProviderID int            `json:"providerId" db:"provider_id"`
	ExternalID sql.NullString `json:"externalId" db:"external_id"`
	CreatedAt  time.Time      `json:"createdAt" db:"created_at"`
	UpdatedAt  sql.NullTime   `json:"updatedAt" db:"updated_at"`
	DeletedAt  sql.NullTime   `json:"deletedAt" db:"deleted_at"`
}

func GetAthleteProviderAccount(ctx context.Context, db *sqlx.DB, providerID int, externalID string) (*AthleteProviderAccount, error) {
	var account AthleteProviderAccount

	err := db.GetContext(ctx, &account, "SELECT * FROM vo2.athlete_provider_accounts WHERE provider_id = $1 AND external_id = $2", providerID, externalID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrAthleteProviderAccountNotFound
		}

		return nil, err
	}

	return &account, nil
}

func GetProviderAthleteAccounts(ctx context.Context, db *sqlx.DB, providerID int) ([]*AthleteProviderAccount, error) {
	var accounts []*AthleteProviderAccount

	err := db.SelectContext(ctx, &accounts, "SELECT * FROM vo2.athlete_provider_accounts WHERE provider_id = $1 AND deleted_at IS NULL", providerID)
	if err != nil {
		return nil, err
	}

	return accounts, nil
}

func UpsertAthleteProviderAccount(ctx context.Context, tx *sqlx.Tx, athleteID uuid.UUID, providerID int, externalID string) (*AthleteProviderAccount, error) {
	var account AthleteProviderAccount

	err := tx.GetContext(ctx, &account, `
	INSERT INTO vo2.athlete_provider_accounts (athlete_id, provider_id, external_id)
	VALUES ($1, $2, $3)
	ON CONFLICT
		(athlete_id, provider_id)
	DO UPDATE SET
		external_id = $3
	RETURNING *
	`, athleteID, providerID, database.ToNullString(externalID))
	if err != nil {
		return nil, err
	}

	return &account, nil
}
