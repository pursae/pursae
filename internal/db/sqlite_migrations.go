package db

import "embed"

// SQLiteMigrationFS holds the SQLite schema: one file for each file of migrations/, with the same
// name (plan §8.2 rule 1; the migration lint checks the pairs). 0001_init.sql is the whole schema as
// of the first SQLite release, generated from the PostgreSQL one (internal/db/sqlite,
// TestGenerateSQLiteSchema); the twins of the migrations before it are empty steps that say so.
// Every later migration has a real SQLite twin. internal/db/sqlite runs them.
//
//go:embed migrations_sqlite/*.sql
var SQLiteMigrationFS embed.FS
