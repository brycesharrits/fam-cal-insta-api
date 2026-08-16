package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brycesharrits/fam-cal-insta/internal/domain"
)

type MonthRepo struct {
	db *pgxpool.Pool
}

func NewMonthRepo(db *pgxpool.Pool) *MonthRepo {
	return &MonthRepo{db: db}
}

const monthSelectColumns = `
	id, project_id, month,
	COALESCE(reference_photo_asset_id, ''),
	COALESCE(reference_image_url, ''),
	COALESCE(prompt, ''),
	COALESCE(generated_image_url, ''),
	COALESCE(creation_id::text, ''),
	status, created_at, updated_at`

func scanMonth(rowScan func(dest ...any) error, m *domain.CalendarMonth) error {
	return rowScan(
		&m.ID, &m.ProjectID, &m.Month,
		&m.ReferencePhotoAssetID, &m.ReferenceImageURL, &m.Prompt,
		&m.GeneratedImageURL, &m.CreationID,
		&m.Status, &m.CreatedAt, &m.UpdatedAt,
	)
}

func (r *MonthRepo) Upsert(ctx context.Context, m *domain.CalendarMonth) error {
	query := `
		INSERT INTO calendar_months (project_id, month, reference_photo_asset_id, reference_image_url, prompt, status)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (project_id, month) DO UPDATE SET
			reference_photo_asset_id = EXCLUDED.reference_photo_asset_id,
			reference_image_url      = EXCLUDED.reference_image_url,
			prompt                   = EXCLUDED.prompt,
			status                   = EXCLUDED.status,
			updated_at               = NOW()
		RETURNING id, created_at, updated_at`
	return r.db.QueryRow(ctx, query,
		m.ProjectID, m.Month, m.ReferencePhotoAssetID, m.ReferenceImageURL, m.Prompt, m.Status,
	).Scan(&m.ID, &m.CreatedAt, &m.UpdatedAt)
}

func (r *MonthRepo) FindByProjectID(ctx context.Context, projectID string) ([]*domain.CalendarMonth, error) {
	query := `SELECT` + monthSelectColumns + ` FROM calendar_months WHERE project_id = $1 ORDER BY month ASC`
	rows, err := r.db.Query(ctx, query, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var months []*domain.CalendarMonth
	for rows.Next() {
		m := &domain.CalendarMonth{}
		if err := scanMonth(rows.Scan, m); err != nil {
			return nil, err
		}
		months = append(months, m)
	}
	return months, rows.Err()
}

func (r *MonthRepo) FindByID(ctx context.Context, id string) (*domain.CalendarMonth, error) {
	query := `SELECT` + monthSelectColumns + ` FROM calendar_months WHERE id = $1`
	m := &domain.CalendarMonth{}
	err := scanMonth(r.db.QueryRow(ctx, query, id).Scan, m)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return m, err
}

// UpdateGeneratedImage sets the month's generated image URL, its creation link,
// and its status in one write. Pass empty strings to clear either field
// (regeneration in progress, or a failed generation).
func (r *MonthRepo) UpdateGeneratedImage(ctx context.Context, id, imageURL, creationID string, status domain.MonthStatus) error {
	_, err := r.db.Exec(ctx,
		`UPDATE calendar_months
		    SET generated_image_url = $1,
		        creation_id         = NULLIF($2, '')::uuid,
		        status              = $3,
		        updated_at          = NOW()
		  WHERE id = $4`,
		imageURL, creationID, status, id,
	)
	return err
}

func (r *MonthRepo) UpdatePromptAndRef(ctx context.Context, id, prompt, refImageURL string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE calendar_months SET prompt=$1, reference_image_url=$2, updated_at=NOW() WHERE id=$3`,
		prompt, refImageURL, id,
	)
	return err
}

// SetCreation links (or unlinks with an empty creationID) a Creation to a month
// and marks the slot complete. Used by the library-driven swap endpoint. The
// month's generated_image_url is denormalized from the creation for now so
// existing iOS clients keep rendering; that column goes away in a later phase.
func (r *MonthRepo) SetCreation(ctx context.Context, monthID, creationID string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE calendar_months
		    SET creation_id         = NULLIF($1, '')::uuid,
		        generated_image_url = COALESCE(
		            (SELECT image_url FROM creations WHERE id = NULLIF($1, '')::uuid),
		            ''
		        ),
		        status              = CASE WHEN NULLIF($1, '') IS NULL THEN 'pending' ELSE 'complete' END,
		        updated_at          = NOW()
		  WHERE id = $2`,
		creationID, monthID,
	)
	return err
}

// IsUsingCreation returns true if any calendar month currently references
// the given creation. Callers use this to enforce 409 in_use on delete.
func (r *MonthRepo) IsUsingCreation(ctx context.Context, creationID string) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM calendar_months WHERE creation_id = $1)`,
		creationID,
	).Scan(&exists)
	return exists, err
}
