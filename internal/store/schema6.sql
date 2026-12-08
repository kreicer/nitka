-- The content hash stopped counting links to wiki pages: cached hashes are
-- stale, so drop them and reprocess every space from scratch.
DELETE FROM hash_at_commit;
UPDATE spaces SET last_processed = '';
