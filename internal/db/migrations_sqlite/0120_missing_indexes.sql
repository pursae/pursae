-- SQLite twin of migrations/0120_missing_indexes.sql. Indexes for lookups and clean-ups that
-- scanned their table: foreign keys a user delete cascades through (app_passwords, oauth_codes,
-- audit_log, post_revisions), the expiry sweeps (sessions, transients, oauth_codes, oauth_tokens,
-- login_attempts: the scheduler deletes by created_at), an OAuth client's tokens, and a menu
-- item's children.
CREATE INDEX IF NOT EXISTS app_passwords_user ON app_passwords (user_id);
CREATE INDEX IF NOT EXISTS sessions_expires ON sessions (expires_at);
CREATE INDEX IF NOT EXISTS transients_expires ON transients (expires_at) WHERE expires_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS login_attempts_created ON login_attempts (created_at);
CREATE INDEX IF NOT EXISTS oauth_codes_expires ON oauth_codes (expires_at);
CREATE INDEX IF NOT EXISTS oauth_codes_user ON oauth_codes (user_id);
CREATE INDEX IF NOT EXISTS oauth_tokens_refresh_expires ON oauth_tokens (refresh_expires_at);
CREATE INDEX IF NOT EXISTS oauth_tokens_client ON oauth_tokens (client_id);
CREATE INDEX IF NOT EXISTS audit_log_user ON audit_log (user_id);
CREATE INDEX IF NOT EXISTS post_revisions_author ON post_revisions (author_id);
CREATE INDEX IF NOT EXISTS menu_items_parent ON menu_items (parent_id);
-- The 404 old-slug lookup (store.PostByOldSlug): PostgreSQL's posts_meta GIN index serves its
-- containment test; SQLite has none, so the query also asks meta ? '_wp_old_slug' (translated to
-- the pursae_jhas term below) and this partial index holds only the posts that ever changed slug.
CREATE INDEX IF NOT EXISTS posts_old_slug ON posts (type, status, id) WHERE pursae_jhas(meta, '_wp_old_slug');
