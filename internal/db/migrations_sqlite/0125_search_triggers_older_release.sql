-- 0122 wrote the triggers that fill posts_fts with pursae_fold_accents(), a function releases before 0.9.0 do
-- not have: a site that went back to one of them could not save a post, page or product. The same folding in
-- functions those releases know (db.FoldSQL: the letters are db.FoldFirst, FoldLetters, FoldMarks and FoldPlain).
-- The index holds the same words as before, so it is not written again.
DROP TRIGGER IF EXISTS posts_fts_insert;
DROP TRIGGER IF EXISTS posts_fts_update;
CREATE TRIGGER posts_fts_insert AFTER INSERT ON posts FOR EACH ROW BEGIN
	INSERT INTO posts_fts (rowid, title, excerpt, content, stem) SELECT NEW.id,
		pursae_translate(pursae_lower(coalesce(NEW.title, '')), ' eairntslodmupkcyhgbfvzwjxqıİàáâãäåāăąçćĉċčďđèéêëēĕėęěĝğġģĥħìíîïĩīĭįĵķĺļľłñńņňòóôõöøōŏőŕŗřśŝşšșţťŧțùúûüũūŭůűųŵýÿŷźżž̧̨̦̇̀́̂̃̄̆̈̊̋̌', ' eairntslodmupkcyhgbfvzwjxqiiaaaaaaaaacccccddeeeeeeeeegggghhiiiiiiiijkllllnnnnooooooooorrrsssssttttuuuuuuuuuuwyyyzzz'),
		pursae_translate(pursae_lower(coalesce(NEW.excerpt, '')), ' eairntslodmupkcyhgbfvzwjxqıİàáâãäåāăąçćĉċčďđèéêëēĕėęěĝğġģĥħìíîïĩīĭįĵķĺļľłñńņňòóôõöøōŏőŕŗřśŝşšșţťŧțùúûüũūŭůűųŵýÿŷźżž̧̨̦̇̀́̂̃̄̆̈̊̋̌', ' eairntslodmupkcyhgbfvzwjxqiiaaaaaaaaacccccddeeeeeeeeegggghhiiiiiiiijkllllnnnnooooooooorrrsssssttttuuuuuuuuuuwyyyzzz'),
		pursae_translate(pursae_lower(pursae_regexp_replace(coalesce(NEW.content, ''), '<[^>]*>', ' ', 'g')), ' eairntslodmupkcyhgbfvzwjxqıİàáâãäåāăąçćĉċčďđèéêëēĕėęěĝğġģĥħìíîïĩīĭįĵķĺļľłñńņňòóôõöøōŏőŕŗřśŝşšșţťŧțùúûüũūŭůűųŵýÿŷźżž̧̨̦̇̀́̂̃̄̆̈̊̋̌', ' eairntslodmupkcyhgbfvzwjxqiiaaaaaaaaacccccddeeeeeeeeegggghhiiiiiiiijkllllnnnnooooooooorrrsssssttttuuuuuuuuuuwyyyzzz'),
		pursae_stem(coalesce(NEW.title, '') || ' ' || coalesce(NEW.excerpt, '') || ' ' || pursae_regexp_replace(coalesce(NEW.content, ''), '<[^>]*>', ' ', 'g'),
			(SELECT cfg FROM search_stem_state));
END;
CREATE TRIGGER posts_fts_update AFTER UPDATE OF title, excerpt, content ON posts FOR EACH ROW BEGIN
	DELETE FROM posts_fts WHERE rowid = OLD.id;
	INSERT INTO posts_fts (rowid, title, excerpt, content, stem) SELECT NEW.id,
		pursae_translate(pursae_lower(coalesce(NEW.title, '')), ' eairntslodmupkcyhgbfvzwjxqıİàáâãäåāăąçćĉċčďđèéêëēĕėęěĝğġģĥħìíîïĩīĭįĵķĺļľłñńņňòóôõöøōŏőŕŗřśŝşšșţťŧțùúûüũūŭůűųŵýÿŷźżž̧̨̦̇̀́̂̃̄̆̈̊̋̌', ' eairntslodmupkcyhgbfvzwjxqiiaaaaaaaaacccccddeeeeeeeeegggghhiiiiiiiijkllllnnnnooooooooorrrsssssttttuuuuuuuuuuwyyyzzz'),
		pursae_translate(pursae_lower(coalesce(NEW.excerpt, '')), ' eairntslodmupkcyhgbfvzwjxqıİàáâãäåāăąçćĉċčďđèéêëēĕėęěĝğġģĥħìíîïĩīĭįĵķĺļľłñńņňòóôõöøōŏőŕŗřśŝşšșţťŧțùúûüũūŭůűųŵýÿŷźżž̧̨̦̇̀́̂̃̄̆̈̊̋̌', ' eairntslodmupkcyhgbfvzwjxqiiaaaaaaaaacccccddeeeeeeeeegggghhiiiiiiiijkllllnnnnooooooooorrrsssssttttuuuuuuuuuuwyyyzzz'),
		pursae_translate(pursae_lower(pursae_regexp_replace(coalesce(NEW.content, ''), '<[^>]*>', ' ', 'g')), ' eairntslodmupkcyhgbfvzwjxqıİàáâãäåāăąçćĉċčďđèéêëēĕėęěĝğġģĥħìíîïĩīĭįĵķĺļľłñńņňòóôõöøōŏőŕŗřśŝşšșţťŧțùúûüũūŭůűųŵýÿŷźżž̧̨̦̇̀́̂̃̄̆̈̊̋̌', ' eairntslodmupkcyhgbfvzwjxqiiaaaaaaaaacccccddeeeeeeeeegggghhiiiiiiiijkllllnnnnooooooooorrrsssssttttuuuuuuuuuuwyyyzzz'),
		pursae_stem(coalesce(NEW.title, '') || ' ' || coalesce(NEW.excerpt, '') || ' ' || pursae_regexp_replace(coalesce(NEW.content, ''), '<[^>]*>', ' ', 'g'),
			(SELECT cfg FROM search_stem_state));
END;
