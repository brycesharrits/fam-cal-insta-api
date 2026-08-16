package domain

import (
	"encoding/json"
	"time"
)

// Creation is a persisted image generation — a first-class user asset
// that can be referenced by any medium (calendar, holiday cards, etc.).
type Creation struct {
	ID                string          `db:"id"`
	UserID            string          `db:"user_id"`
	ImageURL          string          `db:"image_url"`
	ThumbnailURL      string          `db:"thumbnail_url"`
	ReferenceImageURL string          `db:"reference_image_url"`
	Prompt            string          `db:"prompt"`
	Provider          string          `db:"provider"`
	Theme             string          `db:"theme"`
	SourcePhotoRefs   json.RawMessage `db:"source_photo_refs"`
	Metadata          json.RawMessage `db:"metadata"`
	CreatedAt         time.Time       `db:"created_at"`
}
