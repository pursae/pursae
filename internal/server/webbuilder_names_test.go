package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"wpgo/internal/webbuilder"
)

// Turkish page and kit names: titles start with the right capital ("Ürünler", not a broken byte
// from a byte-wise upper-casing), and kit files may be named the way people name them.
func TestWBTurkishNames(t *testing.T) {
	for in, want := range map[string]string{"ürünler": "Ürünler", "şube": "Şube", "özel klinik": "Özel klinik", "about": "About", "": ""} {
		if got := wbUpperFirst(in); got != want {
			t.Errorf("wbUpperFirst(%q) = %q, want %q", in, got, want)
		}
	}
	for _, ok := range []string{"img/ürün.jpg", "img/Ekran görüntüsü (2).png", "css/stil & tema.css", "img/foto-1.webp", "u\u0308r.jpg"} {
		if _, good := wbKitRel(ok); !good {
			t.Errorf("wbKitRel(%q) refused", ok)
		}
	}
	if got, _ := wbKitRel("u\u0308r.jpg"); got != "ür.jpg" {
		t.Errorf("kit names are not NFC: %q", got)
	}
	for _, bad := range []string{"../x.css", "a/ b.css", "a /b.css", "a  b.css", "a.php", ".hidden.css"} {
		if _, good := wbKitRel(bad); good {
			t.Errorf("wbKitRel(%q) accepted", bad)
		}
	}
}

// A form's repeated names (ticked checkboxes, a select multiple) reach validation with every
// value; the runtime's own fields and captcha tokens keep one.
func TestWBFormValuesRepeated(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := url.Values{"hizmet[]": {"Web", "SEO"}, "email": {"a@b.co"}, "wb_hp": {"", "x"}, "cf-turnstile-response": {"t1", "t2"}}.Encode()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	got, _, ok := wbFormValues(c, false)
	if !ok {
		t.Fatalf("refused: %s", w.Body.String())
	}
	if got["hizmet[]"] != "Web"+webbuilder.FormValueSep+"SEO" || got["email"] != "a@b.co" || got["wb_hp"] != "" || got["cf-turnstile-response"] != "t1" {
		t.Errorf("values: %q", got)
	}
}
