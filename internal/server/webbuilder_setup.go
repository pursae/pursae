package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/media"
	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// The setup steps of Web Builder › Get Started ("Set it up step by step"): the site's identity and
// style (step=setup), a ready-made design or a blank page (step=self) and what is still missing, with
// where to find things (step=finish). Every step can be left at any time and opened again later.
//
// Only what the user fills in is saved, through the same checks as the editor's Site settings. Posts,
// pages, menus and templates are never touched: a design is only imported by the Theme Library, which
// asks before it replaces a template.

type wbSetupData struct {
	Name, Tagline string
	LogoURL       string
	CanLogo       bool // the active theme has a logo and the user may upload
	HasStyle      bool // a site style is saved
	Brand         string
	FontPair      string
	Corners       string
	Error         string
	Saved         bool
	Parts         []webbuilder.SitePart
	Store         bool
}

const wbSetupDefaultBrand = "#3d63f5"

var wbSetupBrandRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (s *Server) wbSetupData(c *gin.Context, u *store.User) *wbSetupData {
	v := s.wbSiteSettingsView(c, u)
	d := &wbSetupData{Name: v.Blogname, Tagline: v.Blogdescription, CanLogo: v.SupportsLogo && v.CanUpload,
		Brand: wbSetupDefaultBrand, FontPair: "modern", Corners: "soft", Parts: s.wbSiteParts(c), Store: s.gooOn()}
	if v.CustomLogo != nil {
		d.LogoURL = v.CustomLogo.URL
	}
	if st := v.SiteStyle; st != nil {
		d.HasStyle, d.FontPair, d.Corners = true, st.FontPair, st.Corners
		if wbSetupBrandRe.MatchString(st.Brand) {
			d.Brand = st.Brand
		}
	}
	return d
}

// wbSetupSave stores the setup form; the message says what is wrong when it returns false.
func (s *Server) wbSetupSave(c *gin.Context, u *store.User, d *wbSetupData) error {
	theme := s.activeTheme()
	values := map[string]string{}
	name, tagline := strings.TrimSpace(c.PostForm("blogname")), strings.TrimSpace(c.PostForm("blogdescription"))
	d.Tagline = tagline
	if name == "" {
		return errors.New("Give your website a name.")
	}
	d.Name = name
	if name != s.settings.String("blogname") {
		values["blogname"] = name
	}
	if tagline != s.settings.String("blogdescription") {
		values["blogdescription"] = tagline
	}
	var style *webbuilder.SiteSettings
	if c.PostForm("set_style") == "1" {
		brand := c.PostForm("brand")
		if !wbSetupBrandRe.MatchString(brand) {
			return errors.New("Choose a main color.")
		}
		d.Brand, d.FontPair, d.Corners = brand, c.PostForm("font_pair"), c.PostForm("corners")
		// The fonts and font files chosen in the editor stay.
		st := webbuilder.SiteSettings{}
		if cur := s.wbSiteStyle(); cur != nil {
			st = *cur
			if st.FontPair != d.FontPair { // another pair: its own fonts show again
				st.HeadingFont, st.HeadingWeight, st.BodyFont, st.BodyWeight = "", nil, "", nil
			}
		}
		st.Brand, st.FontPair, st.Corners = d.Brand, d.FontPair, d.Corners
		b, _ := json.Marshal(st)
		var err error
		if style, err = wbParseSiteStyle(b); err != nil {
			return errors.New("Choose a font style and a corner style.")
		}
	}
	if d.CanLogo {
		if fh, err := c.FormFile("logo"); err == nil && fh.Size > 0 {
			f, err := fh.Open()
			if err != nil {
				return errors.New("The logo could not be uploaded.")
			}
			defer f.Close()
			if !strings.HasPrefix(media.MimeFor(fh.Filename), "image/") {
				return errors.New("The logo must be an image.")
			}
			a, err := s.insertAttachmentFile(c, fh.Filename, f, u.ID, 0)
			if err != nil {
				return errors.New("The logo could not be uploaded.")
			}
			values["mod:custom_logo"] = strconv.FormatInt(a.ID, 10)
		}
	}
	if len(values) > 0 {
		opts, mods, err := s.czSanitize(c, theme, values)
		if err != nil {
			return err
		}
		if _, ok := values["mod:custom_logo"]; ok {
			opts["theme_mods_"+theme.Slug] = mods
		}
		if err := s.settings.Set(c, opts); err != nil {
			return errors.New("Could not save the settings.")
		}
	}
	if style != nil {
		if err := s.wbSetSiteStyle(c, style); err != nil {
			return errors.New("Could not save the settings.")
		}
	}
	if len(values) > 0 || style != nil {
		s.purgeAll(c)
	}
	return nil
}

// wbSetupPost is the setup form (do=setup): saves it and goes on to the design, or draws the form
// again with what is wrong. It reports whether it answered the request.
func (s *Server) wbSetupPost(c *gin.Context, u *store.User, d *wbStartData) bool {
	d.Setup = s.wbSetupData(c, u)
	if err := s.wbSetupSave(c, u, d.Setup); err != nil {
		d.Setup.Error, d.Step = s.__(c, err.Error()), "setup"
		return false
	}
	s.wbStartMarkDone(c)
	c.Redirect(http.StatusSeeOther, wbStartURL()+"&step=self&setup=1")
	return true
}
