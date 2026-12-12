-- Where an installed theme package came from and the SHA-256 of the exact package installed (#339).
-- A server without a lasting disk (Vercel, a container whose data directory is not a volume) loses
-- <data>/themes when its instance stops; the next instance reinstalls the packages recorded here from
-- Pursae Manager (source 'hub', the same version, checked against package_sha256) or from
-- PURSAE_THEME_LIBRARY_DIR (source 'library'). An uploaded package (source 'upload') cannot be fetched
-- again. Bundled themes keep source ''.
ALTER TABLE themes ADD COLUMN IF NOT EXISTS source text NOT NULL DEFAULT '';
ALTER TABLE themes ADD COLUMN IF NOT EXISTS package_sha256 text NOT NULL DEFAULT '';
