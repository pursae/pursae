package server

import (
	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
)

// The messages of REST errors in the reader's language. WordPress' own are in its language packs, the
// others in web/languages. The error code never changes, and it is what a program should look at.
//
//   - the admin's and the editors' scripts (signed in with the cookie): the user's language,
//   - visitors (the Store API, comments, likes): the language of the page or the site,
//   - programs that send a credential (application passwords, OAuth, store keys, MCP) and the command
//     line: English as before, unless they ask for the user's language with ?_locale=user, WordPress' own parameter.

const restTextKey = "wpgo.rest.text" // func(string) string, set by restAPI.serve

// restMsg is msg as this request's reader gets it; unchanged outside the REST API.
func restMsg(c *gin.Context, msg string) string {
	if f, ok := c.Get(restTextKey); ok {
		if text, ok := f.(func(string) string); ok {
			return text(msg)
		}
	}
	return msg
}

// restText is msg in the language of the request.
func (s *Server) restText(c *gin.Context, msg string) string {
	if s.lang == nil || msg == "" || c.Request == nil {
		return msg
	}
	if _, cli := c.Request.Context().Value(inProcessUser{}).(*store.User); cli { // the command line
		return msg
	}
	if (c.GetHeader("Authorization") != "" || c.Query("consumer_key") != "") && c.Query("_locale") != "user" {
		return msg
	}
	locale := s.siteLocale()
	if v, ok := c.Get(restUserKey); ok {
		if u, _ := v.(*store.User); u != nil {
			if l, _ := u.Meta["locale"].(string); l != "" {
				locale = l
			}
		}
	} else if l := s.pllCurrent(c.Request.Context()); l != nil && l.Locale != "" {
		locale = l.Locale
	}
	if locale == "en_US" {
		return msg
	}
	return s.lang.Catalog(locale).Text(msg)
}
