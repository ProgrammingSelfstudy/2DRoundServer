ALTER TABLE client_release ADD COLUMN boot_manifest_url TEXT NOT NULL DEFAULT '';
ALTER TABLE client_release ADD COLUMN boot_manifest_hash TEXT NOT NULL DEFAULT '';
