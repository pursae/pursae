package main

import (
	"context"
	"fmt"
	"io"
	"log"

	"wpgo/internal/config"
	"wpgo/internal/db/dbopen"
	"wpgo/internal/server"
)

// announceSetupToken prints the install URL, Jupyter style, when this process generated the setup token
// of an uninstalled site. With PURSAE_SETUP_TOKEN the operator already knows the token; when another
// process (or an earlier run) issued it, only its hash is stored, so the log says how to get a new one.
func announceSetupToken(ctx context.Context, cfg config.Config, srv *server.Server) {
	token, err := srv.EnsureSetupToken(ctx)
	switch {
	case err != nil:
		log.Printf("setup token: %v", err)
	case token != "":
		log.Printf("Pursae is not installed yet. To install it, open this URL in your browser:")
		log.Printf("    %s", server.SetupURL(cfg.SiteURL, token))
		logSiteURLHint(cfg)
		log.Printf("The setup token stops working once the site is installed. Run `pursae setup-token` for a new one.")
	case cfg.SetupToken != "" && !srv.Installed():
		log.Printf("Pursae is not installed yet. Open %s/wp-admin/install and enter PURSAE_SETUP_TOKEN.", cfg.SiteURL)
		logSiteURLHint(cfg)
	case !srv.Installed():
		log.Printf("Pursae is not installed yet. A setup token was already issued; run `pursae setup-token` to print a new install URL.")
	}
}

// logSiteURLHint follows an install link printed with the local default address (no PURSAE_SITE_URL):
// on a server the owner opens the same path on the site's own address, and the installer stores that
// address as the site URL (installSiteURL in internal/server/install.go).
func logSiteURLHint(cfg config.Config) {
	if cfg.SiteURLFromRequest {
		log.Printf("PURSAE_SITE_URL is not set: on a server, open the same /wp-admin/install link on the site's own address; the installer keeps the address it is opened at as the site URL.")
	}
}

// setupToken is `pursae setup-token`: the install URL with PURSAE_SETUP_TOKEN, or with a newly issued token
// that replaces the stored one (the old link stops working).
func setupToken(ctx context.Context, cfg config.Config, out io.Writer) error {
	if cfg.SetupToken != "" {
		_, err := fmt.Fprintln(out, server.SetupURL(cfg.SiteURL, cfg.SetupToken))
		return err
	}
	pool, err := dbopen.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer dbopen.Close(pool)
	if _, err := dbopen.Migrate(ctx, pool); err != nil {
		return err
	}
	token, err := server.IssueSetupToken(ctx, pool)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, server.SetupURL(cfg.SiteURL, token)); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "The previous setup token, if any, no longer works. This one stops working once the site is installed.")
	return err
}
