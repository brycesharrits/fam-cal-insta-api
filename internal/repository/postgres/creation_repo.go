package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brycesharrits/fam-cal-insta/internal/domain"
)

type CreationRepo struct {
	db *pgxpool.Pool
}

func NewCreationRepo(db *pgxpool.Pool) *CreationRepo {
	return &CreationRepo{db: db}
}

func (r *CreationRepo) Create(ctx context.Context, c *domain.Creation) error {
	query := `
		INSERT INTO creations
			(user_id, image_url, thumbnail_url, reference_image_url,
			 prompt, provider, theme, source_photo_refs, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, created_at`
	return r.db.QueryRow(ctx, query,
		c.UserID, c.ImageURL, nullableString(c.ThumbnailURL), nullableString(c.ReferenceImageURL),
		c.Prompt, c.Provider,
		nullableString(c.Theme), nullableBytes(c.SourcePhotoRefs), nullableBytes(c.Metadata),
	).Scan(&c.ID, &c.CreatedAt)
}

func (r *CreationRepo) FindByID(ctx context.Context, id string) (*domain.Creation, error) {
	query := `
		SELECT id, user_id, image_url, COALESCE(thumbnail_url, ''),
		       COALESCE(reference_image_url, ''),
		       prompt, provider, COALESCE(theme, ''),
		       source_photo_refs, metadata, created_at
		  FROM creations
		 WHERE id = $1`
	c := &domain.Creation{}
	err := r.db.QueryRow(ctx, query, id).Scan(
		&c.ID, &c.UserID, &c.ImageURL, &c.ThumbnailURL, &c.ReferenceImageURL,
		&c.Prompt, &c.Provider,
		&c.Theme, &c.SourcePhotoRefs, &c.Metadata, &c.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

// ListByUser returns creations for a user, ordered by created_at DESC.
// cursor is exclusive — pass the created_at of the last item in the previous page.
// theme and provider are optional filters (empty string = no filter).
func (r *CreationRepo) ListByUser(
	ctx context.Context,
	userID string,
	limit int,
	cursor *time.Time,
	theme, provider string,
) ([]*domain.Creation, error) {
	query := `
		SELECT id, user_id, image_url, COALESCE(thumbnail_url, ''),
		       COALESCE(reference_image_url, ''),
		       prompt, provider, COALESCE(theme, ''),
		       source_photo_refs, metadata, created_at
		  FROM creations
		 WHERE user_id = $1
		   AND ($2::timestamptz IS NULL OR created_at < $2)
		   AND ($3 = '' OR theme = $3)
		   AND ($4 = '' OR provider = $4)
		 ORDER BY created_at DESC
		 LIMIT $5`
	rows, err := r.db.Query(ctx, query, userID, cursor, theme, provider, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*domain.Creation
	for rows.Next() {
		c := &domain.Creation{}
		if err := rows.Scan(
			&c.ID, &c.UserID, &c.ImageURL, &c.ThumbnailURL, &c.ReferenceImageURL,
			&c.Prompt, &c.Provider,
			&c.Theme, &c.SourcePhotoRefs, &c.Metadata, &c.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *CreationRepo) Delete(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM creations WHERE id = $1`, id)
	return err
}
