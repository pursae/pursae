package sqlite

import (
	"context"
	"testing"

	"wpgo/internal/db"
)

// The schema guard and the readiness count run on SQLite as on PostgreSQL: before Migrate every
// migration is pending and nothing is known; after it none is, and schema_meta names this binary.
func TestSchemaGuardOnSQLite(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	want, err := db.Versions()
	if err != nil {
		t.Fatal(err)
	}
	if n, err := db.Pending(ctx, d); err != nil || n != len(want) {
		t.Errorf("Pending before Migrate = %d, %v; want %d", n, err, len(want))
	}
	if st, err := db.CheckSchema(ctx, d, "9.9.9"); err != nil || st.Newer() || st.TooOld() {
		t.Errorf("CheckSchema before Migrate = %+v, %v", st, err)
	}
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if n, err := db.Pending(ctx, d); err != nil || n != 0 {
		t.Errorf("Pending after Migrate = %d, %v", n, err)
	}
	st, err := db.GuardSchema(ctx, d, db.BinaryVersion)
	if err != nil || st.Newer() || st.MinBinary != db.MinCompatibleBinary { // MigratedBy: db.BinaryVersion is set by the server package
		t.Errorf("GuardSchema after Migrate = %+v, %v", st, err)
	}
	// a migration this binary does not know (a newer release migrated the database)
	if _, err := d.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ('9999_from_the_future')`); err != nil {
		t.Fatal(err)
	}
	if st, err := db.CheckSchema(ctx, d, db.BinaryVersion); err != nil || !st.Newer() {
		t.Errorf("CheckSchema with an unknown migration = %+v, %v", st, err)
	}
	// Migrate twice is a no-op
	if err := Migrate(ctx, d); err != nil {
		t.Error(err)
	}
}
