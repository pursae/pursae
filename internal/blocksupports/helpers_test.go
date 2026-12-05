package blocksupports

import (
	"testing"

	tj "wpgo/internal/themejson"
)

func TestPHPJSON(t *testing.T) {
	v, err := tj.Decode([]byte(`[{"type":"flex","justifyContent":"space-between"},true,"var:preset|spacing|40",false,"1.2rem",null,{},1.5,2,"a/b é"]`))
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"type":"flex","justifyContent":"space-between"},true,"var:preset|spacing|40",false,"1.2rem",null,[],1.5,2,"a\/b \u00e9"]`
	if got := phpJSON(v); got != want {
		t.Errorf("phpJSON:\n got %s\nwant %s", got, want)
	}
	if got := phpJSONFloat(3.0); got != "3.0" {
		t.Errorf("phpJSONFloat(3) = %s", got)
	}
	// PHP: 'p-' . substr( md5( json_encode( array( 'a' => 1, 'b' => 'x/y' ) ) ), 0, 8 ).
	if got := uniqueIDFromValues(mustObj(t, `{"a":1,"b":"x/y"}`), "p-"); got != "p-44eda032" {
		t.Errorf("uniqueIDFromValues = %s, want p-44eda032", got)
	}
}

func mustObj(t *testing.T, s string) *tj.Obj {
	t.Helper()
	o, err := tj.DecodeObj([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestTagProcessorAddClass(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`<div class="a">x</div>`, `<div class="a b c">x</div>`},
		{`<div id="x">x</div>`, `<div class="b c" id="x">x</div>`},
		{`<!-- c --><p class='a b'>x</p>`, `<!-- c --><p class='a b c'>x</p>`},
		{`<div class="b">x</div>`, `<div class="b c">x</div>`},
	} {
		p := newTagProcessor(tc.in)
		if !p.nextTag(false) {
			t.Fatalf("no tag in %q", tc.in)
		}
		p.addClass("b", "c")
		if got := p.String(); got != tc.want {
			t.Errorf("addClass(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	p := newTagProcessor(`<div><span class="x">a</span><br/></div>`)
	var names []string
	for p.nextTag(true) {
		n := p.name
		if p.closer {
			n = "/" + n
		}
		names = append(names, n)
	}
	if got := len(names); got != 5 {
		t.Errorf("tags walked: %v", names)
	}
}

func TestSanitizeBlockGap(t *testing.T) {
	if got := sanitizeBlockGap("1rem;}body{x:y"); got != nil {
		t.Errorf("unsafe gap kept: %v", got)
	}
	if got := sanitizeBlockGap("var:preset|spacing|40"); got != "var:preset|spacing|40" {
		t.Errorf("safe gap changed: %v", got)
	}
	o := tj.AsObj(sanitizeBlockGap(mustObj(t, `{"top":"1rem","left":"expression(1)"}`)))
	if o.Value("top") != "1rem" || o.Value("left") != nil {
		t.Errorf("gap object: %v %v", o.Value("top"), o.Value("left"))
	}
}

func TestVariationNamesFromClass(t *testing.T) {
	got := variationNamesFromClass("wp-block-group is-style-default is-style-section-1 foo")
	if len(got) != 1 || got[0] != "section-1" {
		t.Errorf("variationNamesFromClass: %v", got)
	}
}
