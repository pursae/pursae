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
		log.Printf("wpgo: %s %s: %v", c.Request.Method, c.Request.URL.Path, err)
	} else {
		log.Printf("wpgo: %v", err)
	}
	return internalErrorText
}
