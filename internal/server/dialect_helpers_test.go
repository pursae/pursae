package server

import (
	"context"
	"testing"

	"wpgo/internal/db"
	"wpgo/internal/db/dbtest"
)

// failingTrigger makes the database refuse a row event: timing is "BEFORE INSERT", "BEFORE UPDATE"
// or "BEFORE DELETE", cond a boolean SQL expression over NEW/OLD that both dialects read alike
// ("NEW.post_id = 7", "TRUE"). PostgreSQL: a PL/pgSQL trigger function raising an exception; SQLite:
// a trigger with RAISE(ABORT), made past the translator (dbtest.ExecSQLite). The trigger is dropped
// when the test ends.
func failingTrigger(t *testing.T, pool db.DB, name, timing, table, cond string) {
	t.Helper()
	ctx := context.Background()
	if db.IsSQLite(pool) {
		dbtest.ExecSQLite(t, pool, `CREATE TRIGGER `+name+` `+timing+` ON `+table+` FOR EACH ROW WHEN `+cond+`
			BEGIN SELECT RAISE(ABORT, '`+name+`'); END`)
		t.Cleanup(func() { dbtest.ExecSQLite(t, pool, `DROP TRIGGER IF EXISTS `+name) })
		return
	}
	if _, err := pool.Exec(ctx, `CREATE FUNCTION `+name+`() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF `+cond+` THEN RAISE EXCEPTION '`+name+`'; END IF; RETURN COALESCE(NEW, OLD); END $$;
		CREATE TRIGGER `+name+` `+timing+` ON `+table+` FOR EACH ROW EXECUTE FUNCTION `+name+`()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DROP FUNCTION IF EXISTS `+name+`() CASCADE`) })
}
