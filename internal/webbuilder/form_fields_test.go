package webbuilder

import (
	"strings"
	"testing"
)

func customForm(fields string) FormSchema {
	d := &DocState{Sections: []Section{{ID: "s1", Kind: KindForm, Content: map[string]string{"variant": "custom", FormKeyFields: fields, FormKeyList: "brevo"}}}}
	fs, _ := FindForm(d, "s1")
	return fs
}

func TestCustomFormValidate(t *testing.T) {
	fs := customForm(`[
		{"id":"email","type":"email","label":"Mail","required":true},
		{"id":"kind","type":"select","label":"Kind","options":["Person","Company"],"required":true},
		{"id":"vat","type":"text","label":"VAT","required":true,"error":"We need the VAT number.","if":{"field":"kind","op":"is","value":"Company"}},
		{"id":"tags","type":"checkbox","label":"Tags","options":["A, one","B"]},
		{"id":"qty","type":"number","label":"Qty","min":1,"max":5},
		{"id":"day","type":"date","label":"Day"},
		{"id":"web","type":"url","label":"Web"},
		{"id":"ok","type":"consent","label":"OK","required":true},
		{"id":"later","type":"text","label":"x","if":{"field":"nope","op":"filled"}},
		{"id":"email","type":"text","label":"twice"},
		{"id":"Bad Id","type":"text"},
		{"id":"weird","type":"script"}]`)
	if len(fs.Fields) != 9 || fs.List != "brevo" || fs.Fields[8].If != nil || fs.Fields[1].Name != "field_kind" {
		t.Fatalf("schema: %+v", fs)
	}
	good := map[string]string{"email": "a@b.test", "field_kind": "Person", "field_vat": "sent although hidden", "field_tags": "A, one",
		FormMulti + "field_tags": "A, one\nB", "field_qty": "2.5", "field_day": "2026-12-22", "field_web": "https://x.test/", "field_ok": "yes"}
	with := func(kv ...string) map[string]string {
		m := map[string]string{}
		for k, v := range good {
			m[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	clean, errs := fs.Validate(good)
	if len(errs) != 0 || clean["field_vat"] != "" || clean["field_tags"] != "A, one\nB" || clean["field_qty"] != "2.5" {
		t.Fatalf("clean %q errs %v", clean, errs)
	}
	for name, c := range map[string]struct {
		in            map[string]string
		field, reason string
	}{
		"condition":   {with("field_kind", "Company", "field_vat", ""), "field_vat", FormRequired},
		"not offered": {with("field_kind", "Robot"), "field_kind", FormInvalid},
		"one of many": {with(FormMulti+"field_tags", "B\nC"), "field_tags", FormInvalid},
		"too much":    {with("field_qty", "6"), "field_qty", FormInvalid},
		"no number":   {with("field_qty", "NaN"), "field_qty", FormInvalid},
		"date":        {with("field_day", "22.12.2026"), "field_day", FormInvalid},
		"script url":  {with("field_web", "javascript:alert(1)"), "field_web", FormInvalid},
		"consent":     {with("field_ok", ""), "field_ok", FormRequired},
	} {
		if _, errs := fs.Validate(c.in); errs[c.field] != c.reason {
			t.Errorf("%s: %v", name, errs)
		}
	}
}

func TestFormFieldsStored(t *testing.T) {
	for raw, want := range map[string]int{"": 0, "[]": 0, "{": 1, `[{"id":"a","type":"text"},{"id":"a","type":"text"}]`: 1, `[{"id":"a","type":"x"}]`: 1,
		"[" + strings.TrimSuffix(strings.Repeat(`{"id":"a","type":"text"},`, FormFieldsMax+1), ",") + "]": 1} {
		if got := checkFormFields(raw); len(got) != want {
			t.Errorf("%.40s: %v", raw, got)
		}
	}
	if got := formExtensions(".PDF, svg, exe, php, ../x"); len(got) != 1 || got[0] != "pdf" {
		t.Errorf("extensions: %v", got)
	}
	if got := formExtensions("exe"); len(got) != len(formFileTypes) {
		t.Errorf("only blocked types: %v", got)
	}
}
