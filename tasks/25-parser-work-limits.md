# Bound GraphQL validation, XLIFF import, image edits and server render work

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/25-parser-work-limits.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Several parsers and renderers do work that grows faster than the input size, or outside the shared limits.

## Where (v0.6.3 / main)

- GraphQL: `internal/server/headlessgo_graphql.go` `hgGQLPrepare`, `headlessgo_gqlvalidate.go` `hgGQLValidator.sel` (variable values re-walked per reference; suggestions computed for long names; root-field cap checked late)
- XLIFF: `internal/server/golylang_xliff.go` `pllXLIFFImport`, `xliffGroup` (flattening once per enclosing group: depth × units)
- Image editor: `internal/server/imgedit.go` `imageEditorAjax`, `imgeditPreview` (decode and transforms outside `processSem`; `media.DecodeAndProcess` documents that the whole edit counts)
- Web Builder SSR: `internal/server/webbuilder_ssr.go` `wbServerRender`; `internal/webbuilder/ssr.go` `ServerRenderer.invoke` (pool wait ignores request cancellation, no per-principal bound)

## Current behavior

- One anonymous GraphQL request, one translator's XLIFF file, one author's image edits or one contributor's renders can keep CPU/memory busy far beyond what their request size or the shared semaphores intend.

## Expected behavior

- GraphQL validation cost is bounded by the request size (budget charged per walked value node and suggestion; identifier length cap; cheap caps first).
- XLIFF import bounds group depth and unit count and flattens in one pass.
- Every image edit (preview and save) holds a `processSem` slot for decode, transforms and encode.
- SSR waits for a runtime only while the request is alive (context-aware acquire) and limits concurrent renders per principal.

## Suggested approach

- Add a work budget to `hgGQLValidator`; add `maxDepth`/`maxUnits` to the XLIFF decoder; wrap the edit in the same semaphore helper `DecodeAndProcess` uses; make `invoke` take a context and use `select` on the pool channel with `ctx.Done()`, plus a per-user counter.

## Tests to add (fail on main, pass with the change)

- GraphQL document with many references to a large variable → rejected quickly with a budget error.
- XLIFF with deep nesting / too many units → refused.
- Concurrent image previews beyond `cap(processSem)` wait (measured with a test hook).
- SSR call with a cancelled context returns promptly and releases nothing it did not take.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
