package server

import (
	"log"

	"github.com/gin-gonic/gin"
)

// internalErrorText is what a visitor or administrator sees when a handler fails unexpectedly. The
// error itself (database and driver texts name tables, columns and values) goes to the server log only,
// as restInternalError does for the REST API.
const internalErrorText = "Something went wrong. The error was written to the server log."

// internalError logs err with the request it failed and returns internalErrorText for the response body.
func internalError(c *gin.Context, err error) string {
	if c != nil && c.Request != nil {
		// %q escapes control characters, so a crafted path cannot forge log lines.
		log.Printf("wpgo: %s %q: %q", c.Request.Method, c.Request.URL.Path, err.Error()) //nolint:gosec // G706: the method is a validated HTTP token, the path and the error are quoted
	} else {
		log.Printf("wpgo: %q", err.Error()) //nolint:gosec // G706: the error is quoted
	}
	return internalErrorText
}
