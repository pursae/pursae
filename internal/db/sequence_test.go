package db

import "testing"

func TestNextvalSQL(t *testing.T) {
	if got := NextvalSQL("pll_translation_groups"); got != "nextval('pll_translation_groups')" {
		t.Fatalf("NextvalSQL = %q", got)
	}
	for _, bad := range []string{"", "Seq", "a'b", "a); DROP TABLE x; --", "1seq"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("NextvalSQL(%q) did not panic", bad)
				}
			}()
			NextvalSQL(bad)
		}()
	}
}
