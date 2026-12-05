---
title: Converting between PostgreSQL and SQLite
description: Move a site's database from PostgreSQL to SQLite or back with `pursae db convert`.
weight: 34
section: operations
---

Pursae runs on PostgreSQL or on a single SQLite file (SQLite support is in beta). `pursae db convert`
copies a site's database from one to the other, in either direction: a small site that grew moves to
PostgreSQL, a quiet one to SQLite.

```bash
pursae db convert --to=sqlite:///var/lib/pursae/site.db
pursae db convert --to=postgres://pursae:secret@db.internal:5432/pursae
```

Run it with the site's own environment (`DATABASE_URL` names the database you convert *from*), with
the binary that runs the site.

## What it does

1. Opens the target (`--to`), creating a SQLite file if needed, and applies this binary's
   migrations to it. The source and the target must then be at the same migration: run
   `pursae migrate` on the source first if it is behind.
2. Refuses a target that already holds a site (users, posts or settings) unless you pass
   `--force`, which replaces its contents (it asks first; add `--yes` in scripts).
3. Reads every table of the source inside one read-only snapshot and writes it to the target in one
   transaction, in the Backup Manager's row format (JSON lines): booleans, JSON, timestamps,
   binary values and money amounts arrive unchanged, and id counters continue after the copied rows.
   Nothing is written to disk on the way.
4. Compares the row count of every table in the source snapshot and the target and prints them; the
   command fails if one differs.

The source is never written. Only the database moves: media, plugins and themes stay in their
directories, and the options (site address, secret key, plugin settings) are copied as they are,
because it is the same site.

## Steps

1. Stop the server, or switch maintenance mode on: changes made after the snapshot are not copied.
2. Take a backup (Backup Manager, or `pg_dump` / a copy of the SQLite file).
3. Run `pursae db convert --to=<target>`.
4. Set `DATABASE_URL` to the target and start the server.

The old database is left as it was; delete it once the site runs on the new one.

## Targets

| Target | `--to` |
|---|---|
| SQLite, absolute path | `sqlite:///var/lib/pursae/site.db` |
| SQLite, relative to the working directory | `sqlite://./data/site.db` |
| PostgreSQL | `postgres://user:password@host:5432/dbname` (an empty database you created) |

A new SQLite file is created with mode `0600` in a directory with mode `0700`. A path inside the
uploads, themes, plugins or web directory is refused: keep the database outside anything the site
serves. Passwords in `--to` are never printed.

For heavy commerce traffic PostgreSQL is recommended.
