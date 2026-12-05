package sqlcorpus

import (
	"encoding/json"
	"os"
	"testing"
)

func TestDumpForInspection(t *testing.T) {
	out := os.Getenv("SQLCORPUS_DUMP")
	if out == "" {
		t.Skip("SQLCORPUS_DUMP not set")
	}
	qs, err := Collect("../../..", Options{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.MarshalIndent(qs, "", " ")
	if err := os.WriteFile(out, b, 0o644); err != nil {
		t.Fatal(err)
	}
	dyn := 0
	for _, q := range qs {
		if q.Dynamic {
			dyn++
		}
	}
	t.Logf("%d statements, %d dynamic", len(qs), dyn)
}
