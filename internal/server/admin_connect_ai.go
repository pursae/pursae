package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"net/url"
	"strconv"
	"strings"
)

// Connect AI (/wp-admin/ai-access, its own menu under Tools) lists the AI apps that speak MCP. Each row
// says how that app connects: apps that sign in with OAuth (Claude, ChatGPT) only need the site's
// address; the others get an Application Password named after the app and one line to paste, built for
// that app (shown once). A row reads Connected when the user has a password with the app's name or an
// OAuth grant from a client whose name matches.

type aiClient struct {
	Key, Name, Desc string
	OAuth           bool          // signs in on the consent screen: no password
	Where           string        // where the line goes, one short sentence
	Logo            template.HTML // inline SVG, decorative
	match           []string      // lower-case parts of OAuth client / password names that count as this app
	not             []string      // parts that rule a name out (Claude vs Claude Code)
}

var aiClients = []aiClient{
	{Key: "claude-code", Name: "Claude Code", Desc: "Anthropic’s agent in the terminal. One command, and every new session can run the site.",
		Where: "Paste it into a terminal and press Enter. Then start claude.", match: []string{"claude code"}, Logo: aiLogoClaude},
	{Key: "claude", Name: "Claude", Desc: "Claude Desktop and claude.ai. Add the site as a custom connector and approve it; no password to copy.",
		OAuth: true, Where: "Settings › Connectors › Add custom connector: paste the address, then approve the screen this site shows.",
		match: []string{"claude"}, not: []string{"claude code"}, Logo: aiLogoClaude},
	{Key: "chatgpt", Name: "ChatGPT", Desc: "With developer mode on, add the site as a connector and sign in with your account here.",
		OAuth: true, Where: "Settings › Connectors › Create (developer mode): paste the address and sign in.",
		match: []string{"chatgpt", "openai"}, Logo: aiLogoChatGPT},
	{Key: "cursor", Name: "Cursor", Desc: "The AI code editor. One click adds the site to Cursor’s tools.",
		Where: "Click “Add to Cursor”, or paste the JSON into ~/.cursor/mcp.json.", match: []string{"cursor"}, Logo: aiLogoCursor},
	{Key: "vscode", Name: "VS Code", Desc: "GitHub Copilot’s agent mode. One click or one command adds the site.",
		Where: "Click “Add to VS Code”, or paste the command into a terminal.", match: []string{"vs code", "vscode", "copilot"}, Logo: aiLogoVSCode},
	{Key: "gemini", Name: "Gemini CLI", Desc: "Google’s agent in the terminal. One command, like Claude Code.",
		Where: "Paste it into a terminal and press Enter. Then start gemini.", match: []string{"gemini"}, Logo: aiLogoGemini},
	{Key: "antigravity", Name: "Antigravity", Desc: "Google’s agent-first editor. Paste one block into its MCP settings.",
		Where: "Agent panel › ⋯ › MCP Servers › Manage MCP Servers › View raw config (~/.gemini/antigravity/mcp_config.json): paste and save.",
		match: []string{"antigravity"}, Logo: aiLogoAntigravity},
	{Key: "windsurf", Name: "Windsurf", Desc: "The agentic editor. Paste one block into its MCP settings.",
		Where: "Windsurf › Settings › MCP › View raw config (~/.codeium/windsurf/mcp_config.json): paste and save.", match: []string{"windsurf", "codeium"}, Logo: aiLogoWindsurf},
	{Key: "other", Name: "Any other AI app", Desc: "Anything that speaks MCP. Paste three lines into the chat or the app’s settings.",
		Where: "Paste it into the chat (with the site-builder skill) or the app’s MCP settings.", Logo: aiLogoOther},
}

func aiClientByKey(k string) *aiClient {
	for i := range aiClients {
		if aiClients[i].Key == k {
			return &aiClients[i]
		}
	}
	return nil
}

func (a *aiClient) matches(name string) bool {
	n := strings.ToLower(name)
	for _, x := range a.not {
		if strings.Contains(n, x) {
			return false
		}
	}
	for _, m := range a.match {
		if strings.Contains(n, m) {
			return true
		}
	}
	return false
}

// aiClientRow is one row of the Connect AI list.
type aiClientRow struct {
	aiClient
	Connected bool
	Open      bool       // the row is expanded (its line was just created)
	Result    *aiConnect // set once, right after Connect
}

// aiUniqueName is name, or "name 2", "name 3", … when the user already has a password with that name.
func aiUniqueName(taken map[string]bool, name string) string {
	if !taken[strings.ToLower(name)] {
		return name
	}
	for i := 2; ; i++ {
		n := name + " " + strconv.Itoa(i)
		if !taken[strings.ToLower(n)] {
			return n
		}
	}
}

// aiClientRows marks which apps are connected: a password named after the app, or an OAuth grant of
// this user from a client whose name matches (OAuth-only apps: only a grant).
func (s *Server) aiClientRows(c context.Context, userID int64, passwords []*appPassword) []aiClientRow {
	var pwNames, grantNames []string
	for _, p := range passwords {
		pwNames = append(pwNames, p.Name)
	}
	if rows, err := s.store.Pool.Query(c, `SELECT cl.name FROM oauth_tokens t JOIN oauth_clients cl ON cl.client_id = t.client_id WHERE t.user_id = $1`, userID); err == nil {
		for rows.Next() {
			var n string
			if rows.Scan(&n) == nil {
				grantNames = append(grantNames, n)
			}
		}
		rows.Close()
	}
	out := make([]aiClientRow, 0, len(aiClients))
	for _, a := range aiClients {
		r := aiClientRow{aiClient: a}
		// OAuth apps count only their grants; the others their own passwords or a grant.
		names := append(append([]string{}, pwNames...), grantNames...)
		for i, n := range names {
			if a.Key == "other" {
				break
			}
			// OAuth apps: a grant that matches, or a key made here under the app's own name.
			if a.OAuth && i < len(pwNames) && !strings.EqualFold(n, a.Name) && !strings.HasPrefix(strings.ToLower(n), strings.ToLower(a.Name)+" ") {
				continue
			}
			if a.OAuth && i < len(pwNames) {
				r.Connected = true
				break
			}
			if a.matches(n) || strings.EqualFold(n, a.Name) || strings.HasPrefix(strings.ToLower(n), strings.ToLower(a.Name)+" ") {
				r.Connected = true
				break
			}
		}
		out = append(out, r)
	}
	return out
}

// aiClientLine fills in the app's own line (and one-click link) on a freshly created connection.
func aiClientLine(k *aiConnect, key, basic string) {
	header := "Basic " + basic
	jsonStr := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	pretty := func(v any) string { b, _ := json.MarshalIndent(v, "", "  "); return string(b) }
	switch key {
	case "cursor":
		cfg := map[string]any{"url": k.Endpoint, "headers": map[string]string{"Authorization": header}}
		k.Line = pretty(map[string]any{"mcpServers": map[string]any{"pursae": cfg}})
		k.Link = "cursor://anysphere.cursor-deeplink/mcp/install?name=pursae&config=" + url.QueryEscape(base64.StdEncoding.EncodeToString([]byte(jsonStr(cfg))))
		k.LinkLabel = "Add to Cursor"
	case "vscode":
		cfg := map[string]any{"name": "pursae", "type": "http", "url": k.Endpoint, "headers": map[string]string{"Authorization": header}}
		k.Line = "code --add-mcp '" + jsonStr(cfg) + "'"
		k.Link = "vscode:mcp/install?" + url.PathEscape(jsonStr(cfg))
		k.LinkLabel = "Add to VS Code"
	case "gemini":
		k.Line = "gemini mcp add --transport http pursae " + k.Endpoint + ` --header "Authorization: ` + header + `"`
	case "windsurf", "antigravity":
		k.Line = pretty(map[string]any{"mcpServers": map[string]any{"pursae": map[string]any{"serverUrl": k.Endpoint, "headers": map[string]string{"Authorization": header}}}})
	case "other", "claude", "chatgpt":
		k.Line = k.Chat
	default: // claude-code
		k.Line = k.ClaudeCode
	}
	k.Multiline = strings.Contains(k.Line, "\n")
}

// aiPrompts are examples of what to ask, shown with a Copy button.
var aiPrompts = []string{
	"Build a home page for my bakery with our opening hours, a menu and a contact form.",
	"Write a blog post about our spring opening and save it as a draft.",
	"Set up a store with these 5 products, shipping in Turkey and card payments.",
	"Check every page’s SEO and fill in the missing titles and descriptions.",
	"Add the Contact page to the main menu and make the footer show our address.",
	"Back up the site, then update everything that has an update.",
	"What changed on the site this week?",
}

// aiAbilities are the areas the MCP tools cover, as short chips.
var aiAbilities = []string{"Pages and Web Builder", "Posts", "Media", "Menus", "Store", "Forum", "Contact forms", "SEO", "Cache", "Users", "Backups", "Themes and plugins", "Settings"}

const aiLogoClaude template.HTML = `<svg viewBox="0 0 24 24" fill="#D97757" aria-hidden="true"><path d="M4.709 15.955l4.72-2.647.08-.23-.08-.128H9.2l-.79-.048-2.698-.073-2.339-.097-2.266-.122-.571-.121L0 11.784l.055-.352.48-.321.686.06 1.52.103 2.278.158 1.652.097 2.449.255h.389l.055-.157-.134-.098-.103-.097-2.358-1.596-2.552-1.688-1.336-.972-.724-.491-.364-.462-.158-1.008.656-.722.881.06.225.061.893.686 1.908 1.476 2.491 1.833.365.304.145-.103.019-.073-.164-.274-1.355-2.446-1.446-2.49-.644-1.032-.17-.619a2.97 2.97 0 01-.104-.729L6.283.134 6.696 0l.996.134.42.364.62 1.414 1.002 2.229 1.555 3.03.456.898.243.832.091.255h.158V9.01l.128-1.706.237-2.095.23-2.695.08-.76.376-.91.747-.492.584.28.48.685-.067.444-.286 1.851-.559 2.903-.364 1.942h.212l.243-.242.985-1.306 1.652-2.064.73-.82.85-.904.547-.431h1.033l.76 1.129-.34 1.166-1.064 1.347-.881 1.142-1.264 1.7-.79 1.36.073.11.188-.02 2.856-.606 1.543-.28 1.841-.315.833.388.091.395-.328.807-1.969.486-2.309.462-3.439.813-.042.03.049.061 1.549.146.662.036h1.622l3.02.225.79.522.474.638-.079.485-1.215.62-1.64-.389-3.829-.91-1.312-.329h-.182v.11l1.093 1.068 2.006 1.81 2.509 2.33.127.578-.322.455-.34-.049-2.205-1.657-.851-.747-1.926-1.62h-.128v.17l.444.649 2.345 3.521.122 1.08-.17.353-.608.213-.668-.122-1.374-1.925-1.415-2.167-1.143-1.943-.14.08-.674 7.254-.316.37-.729.28-.607-.461-.322-.747.322-1.476.389-1.924.315-1.53.286-1.9.17-.632-.012-.042-.14.018-1.434 1.967-2.18 2.945-1.726 1.845-.414.164-.717-.37.067-.662.401-.589 2.388-3.036 1.44-1.882.93-1.086-.006-.158h-.055L4.132 18.56l-1.13.146-.487-.456.061-.746.231-.243 1.908-1.312-.006.006z" fill="#D97757" fill-rule="nonzero" clip-rule="nonzero"/></svg>`

const aiLogoChatGPT template.HTML = `<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M9.205 8.658v-2.26c0-.19.072-.333.238-.428l4.543-2.616c.619-.357 1.356-.523 2.117-.523 2.854 0 4.662 2.212 4.662 4.566 0 .167 0 .357-.024.547l-4.71-2.759a.797.797 0 00-.856 0l-5.97 3.473zm10.609 8.8V12.06c0-.333-.143-.57-.429-.737l-5.97-3.473 1.95-1.118a.433.433 0 01.476 0l4.543 2.617c1.309.76 2.189 2.378 2.189 3.948 0 1.808-1.07 3.473-2.76 4.163zM7.802 12.703l-1.95-1.142c-.167-.095-.239-.238-.239-.428V5.899c0-2.545 1.95-4.472 4.591-4.472 1 0 1.927.333 2.712.928L8.23 5.067c-.285.166-.428.404-.428.737v6.898zM12 15.128l-2.795-1.57v-3.33L12 8.658l2.795 1.57v3.33L12 15.128zm1.796 7.23c-1 0-1.927-.332-2.712-.927l4.686-2.712c.285-.166.428-.404.428-.737v-6.898l1.974 1.142c.167.095.238.238.238.428v5.233c0 2.545-1.974 4.472-4.614 4.472zm-5.637-5.303l-4.544-2.617c-1.308-.761-2.188-2.378-2.188-3.948A4.482 4.482 0 014.21 6.327v5.423c0 .333.143.571.428.738l5.947 3.449-1.95 1.118a.432.432 0 01-.476 0zm-.262 3.9c-2.688 0-4.662-2.021-4.662-4.519 0-.19.024-.38.047-.57l4.686 2.71c.286.167.571.167.856 0l5.97-3.448v2.26c0 .19-.07.333-.237.428l-4.543 2.616c-.619.357-1.356.523-2.117.523zm5.899 2.83a5.947 5.947 0 005.827-4.756C22.287 18.339 24 15.84 24 13.296c0-1.665-.713-3.282-1.998-4.448.119-.5.19-.999.19-1.498 0-3.401-2.759-5.947-5.946-5.947-.642 0-1.26.095-1.88.31A5.962 5.962 0 0010.205 0a5.947 5.947 0 00-5.827 4.757C1.713 5.447 0 7.945 0 10.49c0 1.666.713 3.283 1.998 4.448-.119.5-.19 1-.19 1.499 0 3.401 2.759 5.946 5.946 5.946.642 0 1.26-.095 1.88-.309a5.96 5.96 0 004.162 1.713z" fill-rule="evenodd" clip-rule="evenodd"/></svg>`

const aiLogoCursor template.HTML = `<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" opacity=".35" d="M12 2.5 20.2 7.2v9.6L12 21.5 3.8 16.8V7.2z"/>` +
	`<path fill="currentColor" d="M12 2.5 20.2 7.2 12 12 3.8 7.2z" opacity=".75"/><path fill="currentColor" d="M20.2 7.2 12 21.5V12z"/></svg>`

const aiLogoVSCode template.HTML = `<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="#0078D4" d="M17.2 2.3 21 4.1c.4.2.7.6.7 1.1v13.6c0 .5-.3.9-.7 1.1l-3.8 1.8c-.4.2-.9.1-1.2-.2L8.6 14.6l-3.2 2.5c-.3.2-.7.2-1-.1l-1.1-1c-.3-.3-.3-.8 0-1.1L6.1 12 3.3 9.1c-.3-.3-.3-.8 0-1.1l1.1-1c.3-.3.7-.3 1-.1l3.2 2.5L16 2.5c.3-.3.8-.4 1.2-.2ZM16.9 7.6 11.3 12l5.6 4.4z"/></svg>`

const aiLogoGemini template.HTML = `<svg viewBox="0 0 512 512" aria-hidden="true"><g clip-path="url(#cai-gm-clip0_2486_3558)"><mask id="cai-gm-mask0_2486_3558" style="mask-type:luminance" maskUnits="userSpaceOnUse" x="0" y="0" width="512" height="512"><path d="M418.569 0H93.4308C41.8304 0 0 41.8304 0 93.4308V418.569C0 470.17 41.8304 512 93.4308 512H418.569C470.17 512 512 470.17 512 418.569V93.4308C512 41.8304 470.17 0 418.569 0Z" fill="white"/></mask><g mask="url(#cai-gm-mask0_2486_3558)"><path d="M418.569 0H93.4308C41.8304 0 0 41.8304 0 93.4308V418.569C0 470.17 41.8304 512 93.4308 512H418.569C470.17 512 512 470.17 512 418.569V93.4308C512 41.8304 470.17 0 418.569 0Z" fill="#1E1E2E"/><path d="M419.776 0.00781248C470.82 0.654592 512 42.2332 512 93.4296V418.572L511.992 419.776C511.344 470.82 469.768 512 418.572 512H93.4296C41.83 512 0.00052574 470.168 0 418.572V93.4296C0.000523248 42.2332 41.1792 0.654596 92.2228 0.00781248L93.4296 0H418.572L419.776 0.00781248ZM93.4296 29.8984C58.3424 29.899 29.899 58.3424 29.8984 93.4296V418.572C29.899 453.656 58.3424 482.1 93.4296 482.1H418.572C453.656 482.1 482.1 453.656 482.1 418.572V93.4296C482.1 58.3424 453.656 29.899 418.572 29.8984H93.4296ZM357.926 223.129V301.274L154.754 398.949V342.297L321.199 262.199L154.754 182.106V125.453L357.926 223.129Z" fill="url(#cai-gm-paint0_linear_2486_3558)"/><path d="M419.776 0.00781248C470.82 0.654592 512 42.2332 512 93.4296V418.572L511.992 419.776C511.344 470.82 469.768 512 418.572 512H93.4296C41.83 512 0.00052574 470.168 0 418.572V93.4296C0.000523248 42.2332 41.1792 0.654596 92.2228 0.00781248L93.4296 0H418.572L419.776 0.00781248ZM93.4296 29.8984C58.3424 29.899 29.899 58.3424 29.8984 93.4296V418.572C29.899 453.656 58.3424 482.1 93.4296 482.1H418.572C453.656 482.1 482.1 453.656 482.1 418.572V93.4296C482.1 58.3424 453.656 29.899 418.572 29.8984H93.4296ZM357.926 223.129V301.274L154.754 398.949V342.297L321.199 262.199L154.754 182.106V125.453L357.926 223.129Z" fill="url(#cai-gm-paint1_linear_2486_3558)"/></g></g><defs><linearGradient id="cai-gm-paint0_linear_2486_3558" x1="119.591" y1="257.869" x2="393.343" y2="257.869" gradientUnits="userSpaceOnUse"><stop offset="0.0196292" stop-color="#406AFB"/><stop offset="0.226827" stop-color="#078EFB"/><stop offset="0.418757" stop-color="#939AFF"/><stop offset="0.584515" stop-color="#D698FC"/><stop offset="0.774264" stop-color="#FA6178"/><stop offset="0.97928" stop-color="#F2554F"/></linearGradient><linearGradient id="cai-gm-paint1_linear_2486_3558" x1="0" y1="257.869" x2="512" y2="257.869" gradientUnits="userSpaceOnUse"><stop stop-color="#217BFE"/><stop offset="0.335283" stop-color="#078EFB"/><stop offset="0.7" stop-color="#AC87EB"/><stop offset="1" stop-color="#EE4D5D"/></linearGradient><clipPath id="cai-gm-clip0_2486_3558"><rect width="512" height="512" fill="white"/></clipPath></defs></svg>`

const aiLogoAntigravity template.HTML = `<svg viewBox="0 0 180 180" aria-hidden="true"><path d="M144.248 149.062C151.748 154.688 162.998 150.938 152.685 140.625C121.748 110.625 128.31 28.125 89.8727 28.125C51.4352 28.125 57.9977 110.625 27.0602 140.625C15.8102 151.875 27.9977 154.688 35.4977 149.062C64.5602 129.375 62.6852 94.6875 89.8727 94.6875C117.06 94.6875 115.185 129.375 144.248 149.062Z" fill="#3186FF"/><mask id="cai-ag-mask0_6001_409" style="mask-type:alpha" maskUnits="userSpaceOnUse" x="22" y="28" width="136" height="125"><path d="M144.248 149.062C151.748 154.688 162.998 150.938 152.685 140.625C121.748 110.625 128.31 28.125 89.8727 28.125C51.4352 28.125 57.9977 110.625 27.0602 140.625C15.8102 151.875 27.9977 154.688 35.4977 149.062C64.5602 129.375 62.6852 94.6875 89.8727 94.6875C117.06 94.6875 115.185 129.375 144.248 149.062Z" fill="white"/></mask><g mask="url(#cai-ag-mask0_6001_409)"><g filter="url(#cai-ag-filter0_f_6001_409)"><ellipse cx="36.6225" cy="43.0872" rx="36.6225" ry="43.0872" transform="matrix(-0.112784 0.99362 -0.99362 -0.112781 106.557 -26.4847)" fill="#FFE432"/></g><g filter="url(#cai-ag-filter1_f_6001_409)"><ellipse cx="155.163" cy="54.9292" rx="47.4118" ry="48.4541" transform="rotate(76.9243 155.163 54.9292)" fill="#FC413D"/></g><g filter="url(#cai-ag-filter2_f_6001_409)"><ellipse cx="14.6006" cy="65.4425" rx="49.5515" ry="64.192" transform="rotate(74.1257 14.6006 65.4425)" fill="#00B95C"/></g><g filter="url(#cai-ag-filter3_f_6001_409)"><ellipse cx="14.6006" cy="65.4425" rx="49.5515" ry="64.192" transform="rotate(74.1257 14.6006 65.4425)" fill="#00B95C"/></g><g filter="url(#cai-ag-filter4_f_6001_409)"><ellipse cx="18.1226" cy="67.414" rx="48.5679" ry="53.4688" transform="rotate(45.6065 18.1226 67.414)" fill="#00B95C"/></g><g filter="url(#cai-ag-filter5_f_6001_409)"><ellipse cx="121.837" cy="166.945" rx="46.6356" ry="44.9084" transform="rotate(76.9243 121.837 166.945)" fill="#3186FF"/></g><g filter="url(#cai-ag-filter6_f_6001_409)"><ellipse cx="53.9456" cy="56.8997" rx="53.9456" ry="56.8997" transform="matrix(-0.409539 0.912293 -0.912294 -0.409537 162.811 -25.895)" fill="#FBBC04"/></g><g filter="url(#cai-ag-filter7_f_6001_409)"><path d="M4.21557 239.063C-25.3231 227.467 25.1577 132.061 37.7105 100.085C50.2634 68.1097 84.3853 51.5888 113.924 63.1848C143.463 74.7809 178.474 138.65 165.921 170.626C153.368 202.601 33.7543 250.659 4.21557 239.063Z" fill="#3186FF"/></g><g filter="url(#cai-ag-filter8_f_6001_409)"><path d="M183.197 120.315C175.289 129.545 154.652 124.839 137.102 109.803C119.553 94.7668 111.738 75.0955 119.646 65.8656C127.554 56.6357 148.191 61.3423 165.74 76.3782C183.289 91.414 191.105 111.085 183.197 120.315Z" fill="#749BFF"/></g><g filter="url(#cai-ag-filter9_f_6001_409)"><ellipse cx="148.928" cy="36.7252" rx="71.1018" ry="44.199" transform="rotate(34.0763 148.928 36.7252)" fill="#FC413D"/></g><g filter="url(#cai-ag-filter10_f_6001_409)"><ellipse cx="37.848" cy="46.0346" rx="38.1008" ry="22.1575" transform="rotate(112.516 37.848 46.0346)" fill="#FFEE48"/></g></g><defs><filter id="cai-ag-filter0_f_6001_409" x="4.09591" y="-44.1761" width="111.037" height="98.4416" filterUnits="userSpaceOnUse" color-interpolation-filters="sRGB"><feGaussianBlur stdDeviation="6.25234"/></filter><filter id="cai-ag-filter1_f_6001_409" x="46.2974" y="-53.0009" width="217.731" height="215.86" filterUnits="userSpaceOnUse" color-interpolation-filters="sRGB"><feGaussianBlur stdDeviation="30.2268"/></filter><filter id="cai-ag-filter2_f_6001_409" x="-100.018" y="-36.7558" width="229.238" height="204.397" filterUnits="userSpaceOnUse" color-interpolation-filters="sRGB"><feGaussianBlur stdDeviation="25.6957"/></filter><filter id="cai-ag-filter3_f_6001_409" x="-100.018" y="-36.7558" width="229.238" height="204.397" filterUnits="userSpaceOnUse" color-interpolation-filters="sRGB"><feGaussianBlur stdDeviation="25.6957"/></filter><filter id="cai-ag-filter4_f_6001_409" x="-84.3985" y="-35.003" width="205.042" height="204.834" filterUnits="userSpaceOnUse" color-interpolation-filters="sRGB"><feGaussianBlur stdDeviation="25.6957"/></filter><filter id="cai-ag-filter5_f_6001_409" x="27.9915" y="71.5493" width="187.691" height="190.791" filterUnits="userSpaceOnUse" color-interpolation-filters="sRGB"><feGaussianBlur stdDeviation="24.4184"/></filter><filter id="cai-ag-filter6_f_6001_409" x="-11.8808" y="-98.7085" width="201.38" height="197.45" filterUnits="userSpaceOnUse" color-interpolation-filters="sRGB"><feGaussianBlur stdDeviation="22.1301"/></filter><filter id="cai-ag-filter7_f_6001_409" x="-44.4432" y="19.9522" width="252.513" height="260.404" filterUnits="userSpaceOnUse" color-interpolation-filters="sRGB"><feGaussianBlur stdDeviation="19.7631"/></filter><filter id="cai-ag-filter8_f_6001_409" x="81.1915" y="25.7722" width="140.46" height="134.637" filterUnits="userSpaceOnUse" color-interpolation-filters="sRGB"><feGaussianBlur stdDeviation="17.6843"/></filter><filter id="cai-ag-filter9_f_6001_409" x="55.1499" y="-47.2531" width="187.555" height="167.957" filterUnits="userSpaceOnUse" color-interpolation-filters="sRGB"><feGaussianBlur stdDeviation="14.9365"/></filter><filter id="cai-ag-filter10_f_6001_409" x="-24.2633" y="-27.1515" width="124.223" height="146.372" filterUnits="userSpaceOnUse" color-interpolation-filters="sRGB"><feGaussianBlur stdDeviation="18.4865"/></filter></defs></svg>`

const aiLogoWindsurf template.HTML = `<svg viewBox="0 0 600 600" aria-hidden="true"><path fill="currentColor" d="M594.5 125.1h-5.7a54.7 54.7 0 0 0-54.5 54.9v122.8a44.5 44.5 0 0 1-44 44.4 46 46 0 0 1-36.8-19.3L329.2 148.8A55 55 0 0 0 284 125a55 55 0 0 0-53.9 54.3v123.5a44.3 44.3 0 0 1-80.8 25L10.2 127.5A5.6 5.6 0 0 0 0 130.8v107.1q.1 8.2 4.7 15.1l136.9 197.2a54.2 54.2 0 0 0 99.9-29.5V297.3a44 44 0 0 1 44-44.3c14.7 0 28.4 7.2 36.8 19.3l124.3 179A54 54 0 0 0 492 475c29 0 53.8-24.3 53.8-54.3V297.2a44 44 0 0 1 44-44.3h4.8c3 0 5.5-2.5 5.5-5.6V130.6a5.5 5.5 0 0 0-5.5-5.5z" clip-rule="evenodd"/></svg>`

const aiLogoOther template.HTML = `<svg viewBox="0 0 24 24" aria-hidden="true"><g fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">` +
	`<rect x="4" y="7" width="16" height="12" rx="3.5"/><path d="M12 7V4.2"/><circle cx="12" cy="3.4" r=".9" fill="currentColor"/><path d="M2 11.5v4M22 11.5v4"/></g>` +
	`<circle cx="9" cy="12.6" r="1.4" fill="currentColor"/><circle cx="15" cy="12.6" r="1.4" fill="currentColor"/><path d="M9.5 16h5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>`
