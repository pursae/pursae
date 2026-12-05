package store

// Pursae Forum rows that outlive the member who caused them. Both the personal data eraser
// (internal/server forumPrivacyEraser) and DeleteUser run these with $1 the member's user id, so a
// like a member gave keeps counting for the post and its author when the member is erased or the
// account is deleted.

// ForumAnonymizeLikesSQL keeps the member's likes as anonymous likes (user_id NULL, migration 0109):
// the post's like count and its author's points stay the same. Without it the users foreign key
// (ON DELETE CASCADE) would delete the likes with the account.
const ForumAnonymizeLikesSQL = `UPDATE forum_likes SET user_id = NULL WHERE user_id = $1`

// ForumAnonymizeActorSQLs keep the points ledger rows the member caused for other members (a like
// given, a manual adjustment made) without them. An event is recorded once per (kind, post,
// coalesce(actor_id, 0)) (index forum_points_event), so an event of a post that already has an
// anonymous row of that kind is merged into that row, its points added: the author's points stay
// the same and a second anonymized member does not violate the index. The users foreign key's
// ON DELETE SET NULL would violate it instead, which is why DeleteUser runs these first.
//
// Three statements, run in this order in one transaction (both databases; SQLite has no
// data-modifying WITH). The index makes each step exact: for a (kind, post) other than 'manual'
// there is at most one anonymous row and at most one row of this member.
var ForumAnonymizeActorSQLs = []string{
	// 1. the member's event adds its points to the post's anonymous event of the same kind
	`UPDATE forum_points SET points = points + (SELECT r.points FROM forum_points r
		WHERE r.actor_id = $1 AND r.kind <> 'manual' AND r.kind = forum_points.kind AND r.post_id = forum_points.post_id)
	WHERE actor_id IS NULL AND kind <> 'manual' AND EXISTS (SELECT 1 FROM forum_points r
		WHERE r.actor_id = $1 AND r.kind = forum_points.kind AND r.post_id = forum_points.post_id)`,
	// 2. and goes
	`DELETE FROM forum_points WHERE actor_id = $1 AND kind <> 'manual' AND EXISTS (SELECT 1 FROM forum_points e
		WHERE e.actor_id IS NULL AND e.kind = forum_points.kind AND e.post_id = forum_points.post_id)`,
	// 3. the member's other events stay, anonymous
	`UPDATE forum_points SET actor_id = NULL WHERE actor_id = $1`,
}
