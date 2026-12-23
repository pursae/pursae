package server

import (
	"context"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
)

// Deleting a user is reachable from the Users screen, the command line, wp/v2/users, wc/v3/customers and
// the MCP tools (which call the REST routes). What none of them may do is decided here, and the store
// checks the last administrator once more inside the transaction (store.ErrLastAdministrator).

// userDeleteProblem says why target cannot be deleted by actor, or "" when nothing stands in the way.
// Whether actor may delete users at all is the caller's own check. actor is nil on the command line,
// which works from the server and not from inside an account.
func (s *Server) userDeleteProblem(ctx context.Context, actor, target *store.User) string {
	if actor != nil && target != nil && actor.ID == target.ID {
		return "Sorry, you are not allowed to delete your own account."
	}
	if s.removingLastAdmin(ctx, target, nil) {
		return "Sorry, you are not allowed to delete the last administrator."
	}
	return ""
}

// deleteAccount deletes target for a request and writes the security log entry. The caller purges the cache.
func (s *Server) deleteAccount(c *gin.Context, actor, target *store.User, reassign int64) error {
	if err := s.store.DeleteUser(c, target.ID, reassign); err != nil {
		return err
	}
	s.asAudit(c, asEvent{Event: "user_deleted", Severity: "warning", User: actor, Object: target.Login, Message: "User " + target.Login + " deleted."})
	return nil
}

// userReassign reads the reassign parameter of a user deletion the way WordPress' users controller
// does: the ID of the user who gets the content, or false (also 0) to delete the content with the user.
// given is false when the caller did not say which. An empty value counts as that too: a script whose
// ID variable came out empty must not delete somebody's posts.
func userReassign(v any) (id int64, given, ok bool) {
	switch t := v.(type) {
	case nil:
		return 0, false, true
	case bool:
		return 0, true, !t
	case float64:
		id = int64(t)
		return id, true, id >= 0 && float64(id) == t
	case string:
		switch t = strings.TrimSpace(t); t {
		case "":
			return 0, false, true
		case "false":
			return 0, true, true
		}
		id, err := strconv.ParseInt(t, 10, 64)
		return id, true, err == nil && id >= 0
	}
	return 0, true, false
}

// reassignTarget reports whether the content of the user deleted (id) can go to the user reassign.
func (s *Server) reassignTarget(ctx context.Context, deleted, reassign int64) bool {
	if reassign == deleted {
		return false
	}
	_, err := s.store.UserByID(ctx, reassign)
	return err == nil
}
