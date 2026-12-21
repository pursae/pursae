package webbuilder

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Fields of the custom form design (builder patch 0054): the section's content key formFields holds
// them as JSON. The editor draws the form from the same value (variants/form-fields.ts); the reading
// rules and limits there and here must stay the same.

const (
	FormKeyFields  = "formFields"
	FormKeyList    = "formList"    // mailing list provider that gets the address (FormProviders)
	FormKeyProduct = "formProduct" // Pursae Commerce product paid for after sending

	FormVariantCustom = "custom"

	FormFieldsMax     = 40
	FormFieldOptions  = 60
	FormFieldTextMax  = 300
	FormFieldsJSONMax = 64 << 10
	// FormFilesMax caps the files of one message: they travel with the notification email.
	FormFilesMax = 8 << 20
	FormURLMax   = 2000
	// FormTicked is the stored value of a ticked consent or sign-up box.
	FormTicked = "yes"
	// FormMulti prefixes the values key holding every value of a repeated input, one per line.
	FormMulti = "\x00"
)

// FormTooLarge joins the field reasons for an upload over the limit.
const FormTooLarge = "too_large"

// FormProviders are the values of FormKeyList.
var FormProviders = []string{"mailchimp", "brevo", "mailerlite", "hubspot"}

var formFieldTypes = []string{"text", "email", "tel", "url", "number", "date", "textarea", "select", "radio", "checkbox", "consent", "optin", "file"}

var (
	formFieldIDRE = regexp.MustCompile(`^[a-z0-9_]{1,34}$`)
	formExtRE     = regexp.MustCompile(`^[a-z0-9]{1,8}$`)
)

// formFileTypes is the default of a file field (FILE_ACCEPT in form-fields.ts).
var formFileTypes = []string{"pdf", "doc", "docx", "odt", "xls", "xlsx", "txt", "csv", "jpg", "jpeg", "png", "gif", "webp"}

// FormCondition shows a field only while an earlier one matches; Field is that input's name.
type FormCondition struct {
	Field string `json:"field"`
	Op    string `json:"op"` // is | not | filled
	Value string `json:"value,omitempty"`
}

type formFieldDef struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Label    string         `json:"label"`
	Accept   string         `json:"accept"`
	Error    string         `json:"error"`
	Required bool           `json:"required"`
	Options  []string       `json:"options"`
	Min      *float64       `json:"min"`
	Max      *float64       `json:"max"`
	If       *FormCondition `json:"if"`
}

func cutText(s string) string {
	if utf8.RuneCountInString(s) > FormFieldTextMax {
		return string([]rune(s)[:FormFieldTextMax])
	}
	return s
}

func formInputName(id string) string {
	if slices.Contains(FormFields, id) {
		return id
	}
	return "field_" + id
}

// checkFormFields lists what is wrong with a stored formFields value ("" is fine).
func checkFormFields(raw string) []string {
	if raw == "" {
		return nil
	}
	if len(raw) > FormFieldsJSONMax {
		return []string{"the form fields are too large"}
	}
	var defs []formFieldDef
	if err := json.Unmarshal([]byte(raw), &defs); err != nil {
		return []string{"formFields is not a list of fields"}
	}
	if len(defs) > FormFieldsMax {
		return []string{fmt.Sprintf("more than %d form fields", FormFieldsMax)}
	}
	var out []string
	seen := map[string]bool{}
	for i, d := range defs {
		switch {
		case !formFieldIDRE.MatchString(d.ID) || seen[d.ID]:
			out = append(out, fmt.Sprintf("form field %d: bad or repeated id", i+1))
		case !slices.Contains(formFieldTypes, d.Type):
			out = append(out, fmt.Sprintf("form field %d: unknown type %q", i+1, trunc(d.Type, 40)))
		}
		seen[d.ID] = true
	}
	return out
}

// parseFormFields reads formFields; entries the editor would not draw are left out.
func parseFormFields(raw string) []FormField {
	var defs []formFieldDef
	if len(raw) > FormFieldsJSONMax || json.Unmarshal([]byte(raw), &defs) != nil {
		return nil
	}
	defs = defs[:min(len(defs), FormFieldsMax)]
	out := []FormField{}
	types := map[string]string{} // id → type of the fields before this one
	for _, d := range defs {
		if !formFieldIDRE.MatchString(d.ID) || types[d.ID] != "" || !slices.Contains(formFieldTypes, d.Type) {
			continue
		}
		f := FormField{Name: formInputName(d.ID), Type: d.Type, Label: cutText(d.Label), Required: d.Required, Max: FormOtherMax,
			Error: strings.TrimSpace(cutText(d.Error)), MinValue: d.Min, MaxValue: d.Max}
		switch d.Type {
		case "email":
			f.Max = FormEmailMax
		case "tel":
			f.Max = FormPhoneMax
		case "textarea":
			f.Max = FormMessageMax
		case "url":
			f.Max = FormURLMax
		case "select", "radio", "checkbox":
			f.Max = FormFieldTextMax
			for _, o := range d.Options {
				if o != "" && len(f.Options) < FormFieldOptions {
					f.Options = append(f.Options, cutText(o))
				}
			}
		case "file":
			f.Accept = formExtensions(d.Accept)
		}
		if c := d.If; c != nil && types[c.Field] != "" && types[c.Field] != "file" && (c.Op == "is" || c.Op == "not" || c.Op == "filled") {
			f.If = &FormCondition{Field: formInputName(c.Field), Op: c.Op, Value: cutText(c.Value)}
		}
		types[d.ID] = d.Type
		out = append(out, f)
	}
	return out
}

func formExtensions(list string) []string {
	var out []string
	for _, p := range strings.Split(list, ",") {
		if p = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p), ".")); formExtRE.MatchString(p) && !formBlockedExt[p] {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return formFileTypes
	}
	return out
}

// formBlockedExt: files that run code when opened are never taken, whatever the form allows.
var formBlockedExt = map[string]bool{"exe": true, "com": true, "bat": true, "cmd": true, "msi": true, "scr": true, "pif": true, "vbs": true, "js": true, "jse": true,
	"wsf": true, "hta": true, "jar": true, "ps1": true, "sh": true, "app": true, "dmg": true, "apk": true, "html": true, "htm": true, "xhtml": true, "svg": true, "php": true, "lnk": true, "reg": true}

// Shown reports whether the field's condition holds for the values cleaned so far.
func (f FormField) Shown(clean map[string]string) bool {
	if f.If == nil {
		return true
	}
	got := clean[f.If.Field]
	switch f.If.Op {
	case "filled":
		return got != ""
	case "is":
		return slices.Contains(strings.Split(got, "\n"), f.If.Value)
	}
	return !slices.Contains(strings.Split(got, "\n"), f.If.Value)
}

// checkValue checks a non-empty value of a custom form's field; "" = fine.
func (f FormField) checkValue(v string) string {
	switch f.Type {
	case "select", "radio":
		if !slices.Contains(f.Options, v) {
			return FormInvalid
		}
	case "checkbox":
		for _, x := range strings.Split(v, "\n") {
			if !slices.Contains(f.Options, x) {
				return FormInvalid
			}
		}
	case "consent", "optin":
		if v != FormTicked {
			return FormInvalid
		}
	case "number":
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || (f.MinValue != nil && n < *f.MinValue) || (f.MaxValue != nil && n > *f.MaxValue) {
			return FormInvalid
		}
	case "date":
		if _, err := time.Parse(time.DateOnly, v); err != nil {
			return FormInvalid
		}
	case "url":
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return FormInvalid
		}
	}
	return ""
}
