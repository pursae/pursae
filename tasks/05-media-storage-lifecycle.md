# Remove derived media copies with their source, serve only live storage rows, restrict form attachments

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/05-media-storage-lifecycle.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Three media paths keep or deliver a copy of a file after the file's own state says it should be gone.

## Where (v0.6.3 / main)

- Image service bucket copies: `internal/server/gocdn_img.go` `gocdnImage` (bucket key `gocdn-cache/<2>/<hash of source+version+params>`), `gocdnDropVariants` (local dir only); callers `media.go` `deleteAttachmentRecordAndFiles`, `media_private.go` `mediaSetPrivate`, `imgedit.go`, `media_optimize.go`, `media_regenerate.go`
- Detached storage rows: `internal/server/gocdn_offload.go` `gocdnItemByPath` (rows with `media_id = NULL` kept for the delete retry); `gocdnServeUpload` refuses them, `gocdnImage`, `gocdnFetchSource` and `media_private.go` `mediaPrivateDeliver` do not
- Contact form attachments: `internal/server/gontact_mail.go` `gfSubmission.attachments` (any file under uploads)

## Current behavior

- Image-service variants stored in the bucket stay (public-read, immutable) after the source is made private or deleted; nothing can find the variants of one source in the bucket. `docs/gocdn-features.md` already describes one folder per source (`gocdn-cache/<h2>/<hash>/`).
- After a delete whose object removal failed, the image service URL and previously issued signed private links keep delivering the file.
- A form's 'File attachments' field attaches files from `uploads/private/` (signed links only for editors of the attachment; Commerce downloads for store managers) and `uploads/goocommerce_uploads/`.

## Expected behavior

- Bucket variants live under `gocdn-cache/<h2>/<hash>/` per source and are deleted with the source (make private, delete, edit, regenerate, optimize).
- A row without an attachment is never served by any delivery path.
- The attachments field attaches public uploads only.

## Suggested approach

- Factor the source hash used by `gocdnVariantDir` into `gocdnVariantID(rel)`; bucket key = `"gocdn-cache/" + id + "/" + key + ext`; in `gocdnDropVariants` also list and delete that prefix when the bucket cache is on (background, bounded pages).
- Add `gocdnLiveItemByPath` (nil when `MediaID == 0`) and use it in every delivery path; keep `gocdnItemByPath` for housekeeping.
- Add `gfAttachableRel(rel)`: refuse `mediaIsPrivateRel(rel)` and a first segment of `goocommerce_uploads` (case-insensitive, like `mediaIsPrivateRel`).
- Old flat-layout bucket variants are not migrated; mention 'Empty the processed image cache' / lifecycle rules in the notes.

## Tests to add (fail on main, pass with the change)

- Use the existing `gocdnSite` fixture and `s3fake` bucket.
- Serve a variant, find its new `gocdn-cache/` keys; after Make private / delete they disappear; another upload's variants stay.
- Delete during a storage outage (`fake.FailNext`) → detached row exists; image-service URL and the earlier signed private link no longer deliver.
- `gfSubmission{s: srv}.attachments(...)`: public file attached; `private/` (any case) and `goocommerce_uploads/` not.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
