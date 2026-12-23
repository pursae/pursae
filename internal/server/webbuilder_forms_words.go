package server

import (
	"context"
	"html"
	"regexp"
	"strings"
)

// The ready-made form designs of the builder draw the names and examples of their fields themselves, in
// English (builder/editor/src/builder/sections.tsx, variants/form.tsx): nobody can type them over. The
// published page shows them in the visitor's language.

var wbFormWords = map[string]bool{
	"Name": true, "Your name": true, "Full name": true, "Email": true, "Your email address": true, "Message": true, "Your message": true,
	"Phone": true, "Topic": true, "Subject": true, "Special requests": true, "Number of sites": true, "Note": true, "Guests": true,
	"Day and time": true, "Date": true, "Company": true, "Company (optional)": true, "Write your message…": true, "Write a message…": true,
	"What would you like to talk about?": true, "Type your question": true, "Tell us briefly about your project": true,
	"How can we help you?": true, "Hello, …": true,
	"Allergies, a high chair, a special occasion…": true, "A few lines about your situation…": true,
}

var (
	wbFormWholeRE = regexp.MustCompile(`(?s)<form\b[^>]*\sdata-wb-form\b[^>]*>.*?</form>`)
	wbFormWordRE  = regexp.MustCompile(`(\s(?:placeholder|aria-label)="|<label [^>]*class="sr-only"[^>]*>)([^"<]{3,60})(["<])`)
)

// wbFormTranslate puts the fixed field texts of the builder forms in h into the request's language.
func (s *Server) wbFormTranslate(ctx context.Context, h string) string {
	return wbFormWholeRE.ReplaceAllStringFunc(h, func(form string) string {
		if strings.Contains(form, "data-wb-code-form") {
			return form // an imported design's own words
		}
		return wbFormWordRE.ReplaceAllStringFunc(form, func(m string) string {
			p := wbFormWordRE.FindStringSubmatch(m)
			if !wbFormWords[p[2]] {
				return m
			}
			return p[1] + html.EscapeString(s.frontT(ctx, p[2])) + p[3]
		})
	})
}
