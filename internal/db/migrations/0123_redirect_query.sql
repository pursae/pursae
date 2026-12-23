-- Redirects pass the query string of the old address on to the new one (utm_source and other campaign
-- parameters), unless a rule says otherwise.
ALTER TABLE redirects ADD COLUMN IF NOT EXISTS keep_query boolean NOT NULL DEFAULT true;
