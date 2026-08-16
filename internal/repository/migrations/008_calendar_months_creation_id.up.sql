-- Phase 2 of the Creations library pivot: calendar_months references a
-- Creation instead of owning its own image URL. Kept generated_image_url
-- for now so iOS keeps rendering while its own phase 2 catches up; that
-- column will be dropped in a follow-up migration.

ALTER TABLE calendar_months
    ADD COLUMN creation_id UUID
    REFERENCES creations(id) ON DELETE RESTRICT;

CREATE INDEX idx_calendar_months_creation_id ON calendar_months(creation_id)
    WHERE creation_id IS NOT NULL;
