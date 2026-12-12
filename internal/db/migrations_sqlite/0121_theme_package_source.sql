-- SQLite twin of migrations/0121_theme_package_source.sql: where an installed theme package came from
-- and the SHA-256 of the package installed, so an instance without the files reinstalls it (#339).
ALTER TABLE themes ADD COLUMN source text NOT NULL DEFAULT '';
ALTER TABLE themes ADD COLUMN package_sha256 text NOT NULL DEFAULT '';
