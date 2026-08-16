-- Creations library: a persistent, cross-medium store for every generated image.
-- Replaces the disposable test_generations spike table.

DROP TABLE IF EXISTS test_generations;

CREATE TABLE creations (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    image_url         TEXT NOT NULL,
    thumbnail_url     TEXT,
    prompt            TEXT NOT NULL,
    provider          VARCHAR(64) NOT NULL,
    theme             VARCHAR(255),
    source_photo_refs JSONB,
    metadata          JSONB,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_creations_user_created ON creations(user_id, created_at DESC);
CREATE INDEX idx_creations_theme ON creations(user_id, theme) WHERE theme IS NOT NULL;
