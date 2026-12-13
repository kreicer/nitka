-- Anyone may read the published pages, without signing in.
ALTER TABLE spaces ADD COLUMN public_read boolean NOT NULL DEFAULT false;
