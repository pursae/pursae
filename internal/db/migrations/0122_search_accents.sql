-- Search that finds words whatever accents they are typed with: "cicek" finds "çiçek", "cafe" finds
-- "café", "Fahrrader" finds "Fahrräder". Until now only ı and İ were folded (0105). The search term goes
-- through the same expression in SQL (db.FoldSQL, db.FoldArgSQL), so both sides agree.
--
-- pursae:contract — posts.search is a generated column: its expression can only change by adding it again.
-- The previous release runs on the new column: during a rolling update its searches work, except that a
-- word typed with accents finds only titles until every instance is updated.
ALTER TABLE posts DROP COLUMN IF EXISTS search;
ALTER TABLE posts ADD COLUMN search tsvector GENERATED ALWAYS AS (
	setweight(to_tsvector('simple', translate(lower(title), 'ıİàáâãäåāăąçćĉċčďđèéêëēĕėęěĝğġģĥħìíîïĩīĭįĵķĺļľłñńņňòóôõöøōŏőŕŗřśŝşšșţťŧțùúûüũūŭůűųŵýÿŷźżž̧̨̦̇̀́̂̃̄̆̈̊̋̌', 'iiaaaaaaaaacccccddeeeeeeeeegggghhiiiiiiiijkllllnnnnooooooooorrrsssssttttuuuuuuuuuuwyyyzzz')), 'A') ||
	setweight(to_tsvector('simple', translate(lower(excerpt), 'ıİàáâãäåāăąçćĉċčďđèéêëēĕėęěĝğġģĥħìíîïĩīĭįĵķĺļľłñńņňòóôõöøōŏőŕŗřśŝşšșţťŧțùúûüũūŭůűųŵýÿŷźżž̧̨̦̇̀́̂̃̄̆̈̊̋̌', 'iiaaaaaaaaacccccddeeeeeeeeegggghhiiiiiiiijkllllnnnnooooooooorrrsssssttttuuuuuuuuuuwyyyzzz')), 'B') ||
	setweight(to_tsvector('simple', translate(lower(regexp_replace(content, '<[^>]*>', ' ', 'g')), 'ıİàáâãäåāăąçćĉċčďđèéêëēĕėęěĝğġģĥħìíîïĩīĭįĵķĺļľłñńņňòóôõöøōŏőŕŗřśŝşšșţťŧțùúûüũūŭůűųŵýÿŷźżž̧̨̦̇̀́̂̃̄̆̈̊̋̌', 'iiaaaaaaaaacccccddeeeeeeeeegggghhiiiiiiiijkllllnnnnooooooooorrrsssssttttuuuuuuuuuuwyyyzzz')), 'C')
) STORED;
CREATE INDEX IF NOT EXISTS posts_search ON posts USING gin(search);

-- posts.search_stem keeps its accents: the stemmers know those of their language.

-- The title branch of search follows, under the same index name.
DO $$
DECLARE
	ext_schema text;
BEGIN
	SELECT n.nspname INTO ext_schema FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace
		WHERE e.extname = 'pg_trgm';
	IF ext_schema IS NOT NULL THEN
		DROP INDEX IF EXISTS posts_title_trgm;
		EXECUTE format('CREATE INDEX posts_title_trgm ON posts USING gin (translate(lower(title), %L, %L) %I.gin_trgm_ops)',
			'ıİàáâãäåāăąçćĉċčďđèéêëēĕėęěĝğġģĥħìíîïĩīĭįĵķĺļľłñńņňòóôõöøōŏőŕŗřśŝşšșţťŧțùúûüũūŭůűųŵýÿŷźżž̧̨̦̇̀́̂̃̄̆̈̊̋̌', 'iiaaaaaaaaacccccddeeeeeeeeegggghhiiiiiiiijkllllnnnnooooooooorrrsssssttttuuuuuuuuuuwyyyzzz', ext_schema);
	END IF;
END
$$;
