# Bound request bodies consistently, remove multipart spool files, count batch sub-requests

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/24-request-body-limits.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

The request-size and rate controls have gaps that let one client use more server resources than the documented limits.

## Where (v0.6.3 / main)

- `internal/server/ops_http.go` `opsHandler`, `anonBoundBody`, `anonBodyExempt` (`r.Header.Get("Authorization") != ""` or the query `goo-ajax=addon_upload` on any path lifts the 32 MB anonymous cap); `server.go` `loadUser`
- `internal/server/server.go` routes (`MaxMultipartMemory = 8 << 20`; comment says spool files are removed when the request ends); middlewares `requestOrigin`, `loadUser` parse forms on a `WithContext` copy, so `net/http`'s cleanup does not see the multipart form
- `internal/server/goo_front.go` `gooAcceptsPost`, `gooSiteIntercept`; `goo_ext_compare.go` `gooCmpRoute` parses the form before its own module check
- `internal/server/rest_widgets.go` `restAPI.batch`; `firewall.go` `firewallServe` (per-IP count and URL rules run once per outer request)

## Current behavior

- A junk `Authorization` header or an endpoint parameter gives anonymous requests the 512 MB limit on any path; multipart temp files stay on disk; the compare route spools any store POST body; a batch request runs up to 25 sub-requests (`s.engine.ServeHTTP`, not `firewallServe`) counted as one and not checked by URL rules.

## Expected behavior

- Anonymous requests get the 32 MB cap on every path except the documented endpoints, which bound by their own settings before parsing; an unverified `Authorization` header does not lift it.
- Every multipart spool file is deleted after the response.
- Routes check their module/endpoint before parsing the form.
- Each batch sub-request is counted and checked by the firewall like a top-level request.

## Suggested approach

- Apply the cap whenever `loadUser` found no user (`u == nil`), whatever headers are sent; tie each exemption to its path (contact-form feedback route, the add-on upload route, `xmlrpc.php`); after `c.Next()` call `c.Request.MultipartForm.RemoveAll()` on the request that parsed it (or parse once on the original request); move `gooCmpRoute`'s module check first; call the firewall's counting/rule function for each sub-request in `batch`.

## Tests to add (fail on main, pass with the change)

- Anonymous POST over 32 MB with `Authorization: Basic x` to a non-REST path → 413.
- Multipart POST with a part over 8 MiB → no file left in TMPDIR after the response.
- Batch of 25 sub-requests counts 25 toward the per-IP limit; a sub-request URL matching a firewall rule is blocked.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
