DROP INDEX IF EXISTS idx_calendar_months_creation_id;
ALTER TABLE calendar_months DROP COLUMN IF EXISTS creation_id;
