-- SQLite twin of migrations/0123_redirect_query.sql.
-- Redirects pass the query string of the old address on to the new one (utm_source and other campaign
-- parameters), unless a rule says otherwise.
ALTER TABLE redirects ADD COLUMN keep_query boolean NOT NULL DEFAULT true;
