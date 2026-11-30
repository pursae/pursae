# Apply Memberships plans to forum topics (page, REST, search, replies, mails)

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/01-forum-content-access.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

A Memberships plan can list a forum topic as restricted content: the plan form's content search offers topics (`gmemSearchJSON`, `goo_ext_memberships.go`; its default branch excludes only product/revision/nav_menu_item/attachment) and `gmemValidateRefs` accepts their ids. The forum serves its own URLs and REST routes before the core site query, so `gooGuardSiteQuery` and the `the_content` filter never run for topics, and the plan is not applied anywhere in the forum.

## Where (v0.6.3 / main)

- `internal/server/forum_front.go` `forumSiteIntercept` (called from `site.go` before `gooGuardSiteQuery`)
- `internal/server/forum_views.go` `forumViewTopic` (only `forumTopicVisible` is checked; it also puts `forumExcerpt(t.Content, 40)` into the SEO meta description), search and profile views, whose hits come from `forum_post.go` `forumActivity`
- `internal/server/rest_forum.go` `forumRESTTopic`, `forumRESTTopics`, `forumRESTReplies`, `forumRESTPublicTopic`, `forumRESTTopicJSON`
- `internal/server/forum_post.go` `forumPostReply`; `forum_engage_post.go` `forumPostEngageAction` (subscribe); `rest_forum_engage.go` `forumRESTSubscription`
- `internal/server/forum_engage.go` `forumNotifyReply` (reply excerpt mailed to every follower)
- Rule to reuse: `gmemHidesPost`, `gmemPostPlans`, `gmemPostAccess`, `gmemRestrictedContent`, `gooSingleAccess` in `goo_ext_memberships.go` / `goo_hooks.go`

## Current behavior

- A visitor without the plan reads a listed topic's opening post and replies on `/forums/t/<id>/<slug>/`, `GET /wp-json/forum/v1/topics/<id>`, `.../topics/<id>/replies` and `forums/<id>/topics`, sees reply text in search/profile hits, can reply and subscribe, receives reply mails with the reply text, and the page's meta description carries the opening words.
- The same plan correctly withholds a blog post on its permalink and in `wp/v2`.

## Expected behavior

- `hide_content` mode: the topic page shows the restriction message instead of the opening post and lists no replies; `hide` mode answers 404; `redirect` mode redirects to the plan's page (same as `gooSingleAccess` for posts).
- forum/v1 topic and topic list carry the restriction message as `content.rendered` (like a restricted post in wp/v2); the replies route answers 403.
- Search and profile hits keep title and link, without excerpt; no meta description from the body.
- Replying and subscribing need access to the topic; reply mails include the reply text only for followers who may read the topic.
- Forum moderators, the topic's author and plan members are unaffected.

## Suggested approach

- Add one predicate, e.g. `forumTopicRestricted(ctx, u, t)` = not moderator, not author, and `gmemHidesPost(ctx, u, t.ID)`; plus a helper building the restricted body with `gmemPostPlans` + `gmemPostAccess` + `gmemRestrictedContent`.
- Call it in every forum read/write path listed above (enumerate by the callers of `forumTopicVisible`, `forumRESTPublicTopic`, `forumRESTTopicJSON`). In the topic view call `gooSingleAccess(c, t.ID, "topic")` first for the hide/redirect modes.
- In `forumNotifyReply`, load each follower (`store.UserByID`) and omit the excerpt for those the predicate refuses (the mail is still sent, with title and link).
- Topics are posts rows, so `gmemPostAccess` (plans by id, by term, drip) applies to them as to posts; `gmemIsManager` already exempts store managers.

## Tests to add (fail on main, pass with the change)

- Fixture: forum, a topic listed in a plan (with a reply), a topic outside the plan, `restriction_mode` set per test.
- Visitor without the plan: page, forum/v1 topic, topic list, replies (403), search hit; topic outside the plan stays fully visible (control).
- `hide` mode → 404; `redirect` mode → 302 to the plan page.
- Plan member (after `gmemGrant`) and author read the topic.
- Reply mail: member gets the reply text, follower without the plan does not.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
