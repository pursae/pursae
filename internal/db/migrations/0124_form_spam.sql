-- Pursae Web Builder: a submission that looks like spam is kept and marked instead of thrown away. The
-- column says why: honeypot, fast (sent within two seconds), words (the Discussion screen's disallowed
-- words); empty for a message.
ALTER TABLE web_builder_form_submissions ADD COLUMN IF NOT EXISTS spam text NOT NULL DEFAULT '';
