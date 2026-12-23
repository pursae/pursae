-- SQLite twin of migrations/0122_search_accents.sql.
-- Search that finds words whatever accents they are typed with: "cicek" finds "çiçek", "cafe" finds
-- "café", "Fahrrader" finds "Fahrräder". Until now only ı and İ were folded (0105). The search term goes
-- through the same expression in SQL (db.FoldSQL, db.FoldArgSQL), so both sides agree.
-- posts_fts is filled by triggers: they fold the accents now, and the index is written again. The stemmed
-- words keep their accents: the stemmers know those of their language.
DROP TRIGGER IF EXISTS posts_fts_insert;
DROP TRIGGER IF EXISTS posts_fts_update;
CREATE TRIGGER posts_fts_insert AFTER INSERT ON posts FOR EACH ROW BEGIN
	INSERT INTO posts_fts (rowid, title, excerpt, content, stem) SELECT NEW.id, pursae_fold_accents(coalesce(NEW.title, '')),
		pursae_fold_accents(coalesce(NEW.excerpt, '')), pursae_fold_accents(pursae_regexp_replace(coalesce(NEW.content, ''), '<[^>]*>', ' ', 'g')),
		pursae_stem(coalesce(NEW.title, '') || ' ' || coalesce(NEW.excerpt, '') || ' ' || pursae_regexp_replace(coalesce(NEW.content, ''), '<[^>]*>', ' ', 'g'),
			(SELECT cfg FROM search_stem_state));
END;
CREATE TRIGGER posts_fts_update AFTER UPDATE OF title, excerpt, content ON posts FOR EACH ROW BEGIN
	DELETE FROM posts_fts WHERE rowid = OLD.id;
	INSERT INTO posts_fts (rowid, title, excerpt, content, stem) SELECT NEW.id, pursae_fold_accents(coalesce(NEW.title, '')),
		pursae_fold_accents(coalesce(NEW.excerpt, '')), pursae_fold_accents(pursae_regexp_replace(coalesce(NEW.content, ''), '<[^>]*>', ' ', 'g')),
		pursae_stem(coalesce(NEW.title, '') || ' ' || coalesce(NEW.excerpt, '') || ' ' || pursae_regexp_replace(coalesce(NEW.content, ''), '<[^>]*>', ' ', 'g'),
			(SELECT cfg FROM search_stem_state));
END;
DELETE FROM posts_fts;
INSERT INTO posts_fts (rowid, title, excerpt, content, stem) SELECT id, pursae_fold_accents(coalesce(title, '')),
	pursae_fold_accents(coalesce(excerpt, '')), pursae_fold_accents(pursae_regexp_replace(coalesce(content, ''), '<[^>]*>', ' ', 'g')),
	pursae_stem(coalesce(title, '') || ' ' || coalesce(excerpt, '') || ' ' || pursae_regexp_replace(coalesce(content, ''), '<[^>]*>', ' ', 'g'),
		(SELECT cfg FROM search_stem_state))
	FROM posts;
