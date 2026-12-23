package server

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/skills"
)

// aiConnect is what the Connect form shows once: the new Application Password and the commands
// built from it.
type aiConnect struct {
	Name, Password, Endpoint, Login string
	ClaudeCode, Chat, Env           string
	Line, Link, LinkLabel           string // the chosen app's own line and one-click link (admin_connect_ai.go)
	Multiline                       bool
}

func (s *Server) aiConnectFor(c *gin.Context, login, name, plain string) *aiConnect {
	endpoint := s.oauthIssuer(c) + oauthMCPPath
	basic := base64.StdEncoding.EncodeToString([]byte(login + ":" + plain))
	k := &aiConnect{Name: name, Password: plain, Endpoint: endpoint, Login: login,
		ClaudeCode: "claude mcp add --transport http pursae " + endpoint + ` --header "Authorization: Basic ` + basic + `"`,
		Chat: "Connect to my website through its MCP server and help me run it.\nPursae MCP: " + endpoint + " (Streamable HTTP)\n" +
			"Header: Authorization: Basic " + basic + "\nUser: " + login + "\nApplication Password: " + plain,
		Env: "export PURSAE_URL=" + s.oauthIssuer(c) + " PURSAE_USER=" + login + ` PURSAE_APP_PASSWORD="` + plain + `"`}
	aiClientLine(k, "claude-code", basic)
	return k
}

// aiAccessSkillZip sends the site-builder skill as pursae-site-builder.zip (unzip into ~/.claude/skills).
func (s *Server) aiAccessSkillZip(c *gin.Context) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err := fs.WalkDir(skills.SiteBuilder, skills.SiteBuilderName, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(skills.SiteBuilder, p)
		if err != nil {
			return err
		}
		h := &zip.FileHeader{Name: p, Method: zip.Deflate}
		if strings.HasSuffix(p, ".py") {
			h.SetMode(0o755)
		} else {
			h.SetMode(0o644)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	})
	if err == nil {
		err = zw.Close()
	}
	if err != nil {
		c.String(http.StatusInternalServerError, "Could not build the skill archive.")
		return
	}
	c.Header("Content-Disposition", `attachment; filename="`+skills.SiteBuilderName+`.zip"`)
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "application/zip", buf.Bytes())
}

// Tools › AI Access is the admin side of the MCP server (mcp.go): how to connect an AI tool, every
// OAuth grant on the site with Revoke (each user also sees their own on the profile), and the
// activity log of tool calls that wrote (mcp_audit.go), filterable by tool and client.

type aiActivityRow struct {
	ID       int64
	At       string
	User     string
	Client   string
	Tool     string
	Method   string
	Route    string
	Status   int
	Duration int
	IP       string
}

type aiGrantRow struct {
	ID                          int64
	User, Client, Created, Used string
	Scopes                      string
}

const aiActivityPerPage = 50

func (s *Server) aiAccessScreen(c *gin.Context) {
	u := currentUser(c)
	if !u.Can("manage_options", nil) {
		c.String(http.StatusForbidden, "Sorry, you are not allowed to manage AI access on this site.")
		return
	}
	if c.Query("download") == "skill" {
		s.aiAccessSkillZip(c)
		return
	}
	var connect *aiConnect
	var connectErr, connectFor string
	if c.Request.Method == http.MethodPost && c.PostForm("do") == "connect" {
		if !s.checkNonce(c, "ai-access") {
			s.denyNonce(c)
			return
		}
		// One Application Password with the user's full access (site building needs plugins, themes and
		// settings), shown once together with the ready commands; nothing is redirected so it is never
		// put in a URL.
		// From an app's row (client=…) the password is named after the app, numbered when that name is
		// taken; the free-form name under "For developers" is refused when taken, as on the profile.
		name := strings.TrimSpace(c.PostForm("app_name"))
		cl := aiClientByKey(c.PostForm("client"))
		if cl != nil {
			taken := map[string]bool{}
			if pw, err := s.appPasswords(c, u.ID); err == nil {
				for _, p := range pw {
					taken[strings.ToLower(p.Name)] = true
				}
			}
			base := cl.Name
			if cl.Key == "other" {
				base = "AI app"
			}
			name = aiUniqueName(taken, base)
		} else if name == "" {
			name = "Claude"
		}
		plain, _, err := s.createAppPassword(c, u.ID, name, "", appScopeFullAccess)
		if err != nil {
			connectErr = err.Error()
		} else {
			connect = s.aiConnectFor(c, u.Login, name, plain)
			if cl != nil {
				basic := base64.StdEncoding.EncodeToString([]byte(u.Login + ":" + plain))
				aiClientLine(connect, cl.Key, basic)
				connectFor = cl.Key
			}
		}
	} else if c.Request.Method == http.MethodPost {
		if !s.checkNonce(c, "ai-access") {
			s.denyNonce(c)
			return
		}
		var n int64
		switch c.PostForm("do") {
		case "revoke":
			tag, _ := s.store.Pool.Exec(c, `DELETE FROM oauth_tokens WHERE id::text = $1`, c.PostForm("grant"))
			n = tag.RowsAffected()
		case "clear-log":
			tag, _ := s.store.Pool.Exec(c, `DELETE FROM mcp_activity`)
			n = tag.RowsAffected()
		case "revoke-password": // one of the user's own Application Passwords (the profile's table)
			if ap, err := s.appPasswordByUUID(c, u.ID, c.PostForm("password")); err == nil && s.deleteAppPassword(c, ap.ID) == nil {
				n = 1
			}
		}
		c.Redirect(http.StatusSeeOther, "/wp-admin/ai-access?"+url.Values{"done": {c.PostForm("do")}, "n": {strconv.FormatInt(n, 10)}}.Encode())
		return
	}

	tool, client := c.Query("tool"), c.Query("client")
	page, _ := strconv.Atoi(c.Query("paged"))
	if page < 1 {
		page = 1
	}
	loc := s.loc()
	var total int
	_ = s.store.Pool.QueryRow(c, `SELECT count(*) FROM mcp_activity WHERE ($1 = '' OR tool = $1) AND ($2 = '' OR client ILIKE '%' || $2 || '%')`,
		tool, client).Scan(&total)
	var activity []aiActivityRow
	if rows, err := s.store.Pool.Query(c, `SELECT a.id, a.created_at, coalesce(u.login, ''), a.client, a.tool, a.method, a.route, a.status, a.duration_ms, a.ip
		FROM mcp_activity a LEFT JOIN users u ON u.id = a.user_id
		WHERE ($1 = '' OR a.tool = $1) AND ($2 = '' OR a.client ILIKE '%' || $2 || '%') ORDER BY a.id DESC LIMIT $3 OFFSET $4`,
		tool, client, aiActivityPerPage, (page-1)*aiActivityPerPage); err == nil {
		for rows.Next() {
			var r aiActivityRow
			var at time.Time
			if rows.Scan(&r.ID, &at, &r.User, &r.Client, &r.Tool, &r.Method, &r.Route, &r.Status, &r.Duration, &r.IP) == nil {
				r.At = at.In(loc).Format("2006-01-02 15:04:05")
				activity = append(activity, r)
			}
		}
		rows.Close()
	}
	var tools []string
	if rows, err := s.store.Pool.Query(c, `SELECT DISTINCT tool FROM mcp_activity ORDER BY tool`); err == nil {
		for rows.Next() {
			var t string
			if rows.Scan(&t) == nil {
				tools = append(tools, t)
			}
		}
		rows.Close()
	}
	var grants []aiGrantRow
	if rows, err := s.store.Pool.Query(c, `SELECT t.id, coalesce(u.login, ''), cl.name, t.created_at, t.last_used_at, t.scopes FROM oauth_tokens t
		JOIN oauth_clients cl ON cl.client_id = t.client_id LEFT JOIN users u ON u.id = t.user_id ORDER BY t.id DESC`); err == nil {
		for rows.Next() {
			var g aiGrantRow
			var created time.Time
			var used *time.Time
			var scopes []string
			if rows.Scan(&g.ID, &g.User, &g.Client, &created, &used, &scopes) != nil {
				continue
			}
			g.Created, g.Used, g.Scopes = created.In(loc).Format("January 2, 2006"), "—", scopeLabels(scopes)
			if used != nil {
				g.Used = used.In(loc).Format("January 2, 2006")
			}
			grants = append(grants, g)
		}
		rows.Close()
	}

	passwords, _ := s.appPasswords(c, u.ID)
	clients := s.aiClientRows(c, u.ID, passwords)
	for i := range clients {
		if connect != nil && clients[i].Key == connectFor && connectFor != "other" { // "other": the quick box on top
			clients[i].Open, clients[i].Result, clients[i].Connected = true, connect, true
		}
	}
	connected := 0
	for _, r := range clients {
		if r.Connected {
			connected++
		}
	}

	endpoint := s.oauthIssuer(c) + oauthMCPPath
	remote, _ := json.MarshalIndent(map[string]any{"mcpServers": map[string]any{"pursae": map[string]any{"type": "http", "url": endpoint}}}, "", "  ")
	bridge, _ := json.MarshalIndent(map[string]any{"mcpServers": map[string]any{"pursae": map[string]any{"command": "pursae", "args": []string{"mcp", "--url", s.oauthIssuer(c)}}}}, "", "  ")
	pages := (total + aiActivityPerPage - 1) / aiActivityPerPage
	pageURL := func(p int) string {
		q := url.Values{}
		if tool != "" {
			q.Set("tool", tool)
		}
		if client != "" {
			q.Set("client", client)
		}
		if p > 1 {
			q.Set("paged", strconv.Itoa(p))
		}
		if len(q) == 0 {
			return "/wp-admin/ai-access"
		}
		return "/wp-admin/ai-access?" + q.Encode()
	}
	d := map[string]any{
		"Nonce": s.nonce(c, "ai-access"), "Endpoint": endpoint, "SiteURL": s.oauthIssuer(c),
		"RemoteConfig": string(remote), "BridgeConfig": string(bridge),
		"Grants": grants, "AppPasswords": s.appPasswordRows(c, u), "Activity": activity, "Tools": tools, "Tool": tool, "Client": client,
		"Total": total, "Page": page, "Pages": pages, "PrevURL": pageURL(page - 1), "NextURL": pageURL(page + 1),
		"KeepDays": int(mcpActivityKeep.Hours() / 24),
		"Connect":  connect, "ConnectOAuth": "claude mcp add --transport http pursae " + endpoint,
		"SkillURL": "/wp-admin/ai-access?download=skill", "SkillName": skills.SiteBuilderName, "Login": u.Login,
		"Clients": clients, "ConnectedCount": connected, "Prompts": aiPrompts, "Abilities": aiAbilities,
		// A connection made from "For developers" (no app chosen) shows its result there.
		"ConnectOther": connect != nil && connectFor == "",
		"Quick":        map[bool]*aiConnect{true: connect}[connect != nil && connectFor == "other"],
	}
	var notices []notice
	if connectErr != "" {
		notices = append(notices, notice{Type: "error", Message: template.HTML(template.HTMLEscapeString(connectErr)), Dismissible: true})
	}
	switch c.Query("done") {
	case "revoke":
		notices = append(notices, notice{Type: "success", Message: "Access revoked. The application has to be authorized again.", Dismissible: true})
	case "revoke-password":
		notices = append(notices, notice{Type: "success", Message: "Application password revoked. Tools that used it can no longer reach the site.", Dismissible: true})
	case "clear-log":
		notices = append(notices, notice{Type: "success", Message: template.HTML("Activity log cleared (" + template.HTMLEscapeString(c.Query("n")) + " entries)."), Dismissible: true})
	}
	s.adminPage(c, "ai-access", "Connect AI", "toplevel_page_connect-ai", "admin/ai-access", d, notices...)
}
