-- Nothing to do on PostgreSQL: posts.search is a generated column of built-in functions, which every release
-- runs. SQLite fills its search index with triggers; see migrations_sqlite/0125_search_triggers_older_release.sql.
SELECT 1;
