-- Automatic deletion of unused files. NULL means off, which is the default:
-- files are removed only by an admin.
ALTER TABLE spaces ADD COLUMN file_ttl_days integer CHECK (file_ttl_days BETWEEN 1 AND 3650);
