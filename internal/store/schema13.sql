-- The shared draft is a Yjs document edited live by everyone: draft_updates is
-- its log of binary updates, which browsers merge. gen names one draft, so a
-- browser still holding a published or discarded one cannot write into the
-- next. content is a JSON snapshot that browsers send for file references.
ALTER TABLE drafts
    DROP COLUMN rev,
    ADD COLUMN gen uuid NOT NULL DEFAULT gen_random_uuid(),
    ALTER COLUMN content DROP NOT NULL;

CREATE TABLE draft_updates (
    seq      bigserial PRIMARY KEY,
    space_id bigint NOT NULL,
    page_id  text NOT NULL,
    data     bytea NOT NULL,
    FOREIGN KEY (space_id, page_id) REFERENCES drafts (space_id, page_id) ON DELETE CASCADE
);
CREATE INDEX draft_updates_page ON draft_updates (space_id, page_id, seq);
