ALTER TABLE calendar_projects
    ADD COLUMN layout_shuffle_seed BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN progress_stage      INT    NOT NULL DEFAULT 1;
