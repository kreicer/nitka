-- Drafts are shared: one unpublished version per page, edited by everyone in
-- the space. rev counts saves, so a browser that is behind can tell. user_id is
-- the last editor and may be empty once that person leaves the space.
DELETE FROM drafts d USING drafts e
WHERE d.space_id = e.space_id AND d.page_id = e.page_id
  AND (d.updated_at, d.user_id) < (e.updated_at, e.user_id);
ALTER TABLE drafts
    DROP CONSTRAINT drafts_pkey,
    ADD PRIMARY KEY (space_id, page_id),
    ALTER COLUMN user_id DROP NOT NULL,
    DROP CONSTRAINT drafts_user_id_fkey,
    ADD CONSTRAINT drafts_user_id_fkey FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE SET NULL,
    ADD COLUMN rev bigint NOT NULL DEFAULT 1;
