package webbuilder

import (
	"net/mail"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Form schema (contract §3.5). The fields of a form come from the stored doc, never from the
// request: a `form` section's variant decides which inputs it renders (upstream
// variants/form.tsx), and the live renderer names them after FormFields.

// FormField is one input of a form section.
type FormField struct {
	Name     string   `json:"name"`            // one of FormFields (a code form: also field_<name>)
	Input    string   `json:"input,omitempty"` // a code form: the design's input name ("" = Name)
	Type     string   `json:"type"`            // text | email | tel | date | textarea | select (code forms: checkbox, radio)
	Label    string   `json:"label"`
	Required bool     `json:"required"`
	Max      int      `json:"max"` // characters
	Options  []string `json:"options,omitempty"`

	// Custom forms only (form_fields.go).
	If       *FormCondition `json:"if,omitempty"`
	MinValue *float64       `json:"minValue,omitempty"`
	MaxValue *float64       `json:"maxValue,omitempty"`
	Accept   []string       `json:"accept,omitempty"` // file: extensions
	Error    string         `json:"error,omitempty"`  // the field's own message
}

// FormSchema is the form of one section.
type FormSchema struct {
	SectionID string      `json:"sectionId"`
	Variant   string      `json:"variant"`
	Title     string      `json:"title"` // section title as plain text (mail subject)
	Fields    []FormField `json:"fields"`

	// Per-form overrides of Settings › Web Builder (section content keys, FormKey*); "" = site default.
	To       string `json:"to,omitempty"`       // recipient address(es), comma separated
	Cc       string `json:"cc,omitempty"`       // copy address(es), comma separated
	Success  string `json:"success,omitempty"`  // message after a sent form
	Failure  string `json:"failure,omitempty"`  // message when the form could not be sent
	Redirect string `json:"redirect,omitempty"` // URL or path to open after a sent form
	List     string `json:"list,omitempty"`     // mailing list provider (FormProviders)
	Product  string `json:"product,omitempty"`  // product id paid for after sending
}

// Section content keys that tune a form without changing its fields.
const (
	FormKeyTo       = "formTo"
	FormKeyCc       = "formCc"
	FormKeySuccess  = "formSuccess"
	FormKeyFailure  = "formError"
	FormKeyRedirect = "formRedirect"
)

// FormAddresses parses a comma/semicolon/newline separated list of plain addresses and returns the
// valid ones, de-duplicated (name parts and anything that is not a bare address are dropped).
func FormAddresses(list string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		v := strings.TrimSpace(part)
		a, err := mail.ParseAddress(v)
		if err != nil || a.Name != "" || a.Address != v || !strings.Contains(v[strings.LastIndexByte(v, '@')+1:], ".") {
			continue
		}
		if k := strings.ToLower(v); !seen[k] {
			seen[k] = true
			out = append(out, v)
		}
	}
	return out
}

// FormValueSep joins the values a submission sends under one input name (checkboxes sharing a
// name, a select multiple) in the map FormSchema.Validate reads. Validate checks each value and
// stores them joined by ", "; other fields keep the first.
const FormValueSep = "\x1e"

// Field reasons in FormSchema.Validate (data.fields of wb_form_invalid).
const (
	FormRequired = "required"
	FormInvalid  = "invalid"
	FormTooLong  = "too_long"
)

// formVariants: the inputs each upstream form design renders, in order. "default" is also used
// for unknown or missing variants.
var formVariants = map[string][]string{
	"default":      {"name", "email", "message"},
	"card-center":  {"name", "email", "message"},
	"contact-list": {"name", "email", "choice", "message"},
	"dark":         {"name", "email", "message"},
	"image":        {"name", "email", "message"},
	"underline":    {"name", "email", "message"},
	"newsletter":   {"email"},
	"booking":      {"name", "email", "date", "choice", "message"},
	"map":          {"name", "email", "message"},
	"steps":        {"name", "email", "choice"},
	"chat":         {"name", "email", "message"},
	"faq-notes":    {"name", "email", "message"},
	// Sector designs (builder patch 0041).
	"reservation":   {"date", "choice", "name", "phone", "email", "message"},
	"consultation":  {"name", "phone", "email", "choice", "message"},
	"contact-cards": {"name", "email", "message"},
}

var fieldDefaults = map[string]FormField{
	"name":    {Name: "name", Type: "text", Label: "Name", Max: FormNameMax},
	"email":   {Name: "email", Type: "email", Label: "Email", Required: true, Max: FormEmailMax},
	"phone":   {Name: "phone", Type: "tel", Label: "Phone", Max: FormPhoneMax},
	"message": {Name: "message", Type: "textarea", Label: "Message", Max: FormMessageMax},
	"date":    {Name: "date", Type: "select", Label: "Date", Max: FormOtherMax},
	"choice":  {Name: "choice", Type: "select", Label: "Choice", Max: FormOtherMax},
}

// choiceLabels: the default label of the "choice" select per design.
var choiceLabels = map[string]string{"contact-list": "Topic", "steps": "Sites", "booking": "Time", "reservation": "Guests", "consultation": "Topic"}

// labelKeys: the content key holding a field's visible label.
var labelKeys = map[string]string{"name": "nameLabel", "email": "emailLabel", "phone": "phoneLabel", "message": "messageLabel", "date": "dateLabel", "choice": "timeLabel"}

// choiceLabelKeys: the designs whose "choice" select reads its label from another key (patch 0041).
var choiceLabelKeys = map[string]string{"reservation": "guestsLabel", "consultation": "topicLabel"}

// FormSchemas returns the schema of every visible form section, nested ones included, in
// document order.
func FormSchemas(d *DocState) []FormSchema {
	var out []FormSchema
	var walk func(list []Section, depth int)
	walk = func(list []Section, depth int) {
		if depth > MaxDepth+1 {
			return
		}
		for i := range list {
			s := &list[i]
			if s.Hidden {
				continue
			}
			if s.Kind == KindForm {
				out = append(out, schemaOf(s))
			}
			if s.Kind == KindCode && depth == 0 && s.Content[ContentBinds] != "" {
				// A design's forms bound to the endpoint (codebind.go).
				out = append(out, codeFormSchemas(s.ID, s.Content["html"], ParseCodeBinds(s.Content[ContentBinds]))...)
			}
			for j := range s.Items {
				if s.Items[j].Sub != nil {
					walk([]Section{*s.Items[j].Sub}, depth+1)
				}
			}
		}
	}
	walk(d.Sections, 0)
	return out
}

// FindForm returns the schema of the visible form section with that id.
func FindForm(d *DocState, sectionID string) (FormSchema, bool) {
	for _, f := range FormSchemas(d) {
		if f.SectionID == sectionID {
			return f, true
		}
	}
	return FormSchema{}, false
}

func schemaOf(s *Section) FormSchema {
	variant := s.Content["variant"]
	names, ok := formVariants[variant]
	if !ok && variant != FormVariantCustom {
		variant = "default"
		names = formVariants[variant]
	}
	fs := FormSchema{SectionID: s.ID, Variant: variant, Title: ToPlain(s.Content["title"]),
		To: strings.TrimSpace(s.Content[FormKeyTo]), Cc: strings.TrimSpace(s.Content[FormKeyCc]),
		Success: strings.TrimSpace(ToPlain(s.Content[FormKeySuccess])), Failure: strings.TrimSpace(ToPlain(s.Content[FormKeyFailure])),
		Redirect: strings.TrimSpace(s.Content[FormKeyRedirect]), Product: strings.TrimSpace(s.Content[FormKeyProduct])}
	if l := s.Content[FormKeyList]; slices.Contains(FormProviders, l) {
		fs.List = l
	}
	if variant == FormVariantCustom {
		fs.Fields = parseFormFields(s.Content[FormKeyFields])
		return fs
	}
	for _, n := range names {
		f := fieldDefaults[n]
		if n == "choice" && choiceLabels[variant] != "" {
			f.Label = choiceLabels[variant]
		}
		k := labelKeys[n]
		if n == "choice" && choiceLabelKeys[variant] != "" {
			k = choiceLabelKeys[variant]
		}
		if k != "" {
			if l := strings.TrimSpace(ToPlain(s.Content[k])); l != "" {
				f.Label = l
			}
		}
		// A contact form without a message is not useful; the newsletter only asks for email.
		if n == "message" && variant != "booking" && variant != "reservation" {
			f.Required = true
		}
		fs.Fields = append(fs.Fields, f)
	}
	return fs
}

// Validate checks submitted values against the schema. clean holds the trimmed values of the
// schema's fields (others are ignored); errs maps field → FormRequired | FormInvalid | FormTooLong.
func (fs FormSchema) Validate(values map[string]string) (clean map[string]string, errs map[string]string) {
	clean = map[string]string{}
	errs = map[string]string{}
	for _, f := range fs.Fields {
		in := f.Name
		if f.Input != "" {
			in = f.Input
		}
		if f.Type == "file" || !f.Shown(clean) { // files: the server checks the uploads
			continue
		}
		multi, sep := false, ", "
		if fs.Variant == FormVariantCustom && f.Type == "checkbox" { // kept one per line: an option may hold a comma
			multi, sep = true, "\n"
		}
		raw := values[in]
		choice := f.Type == "select" || f.Type == "radio" || f.Type == "checkbox"
		var parts []string
		if strings.Contains(raw, FormValueSep) {
			parts = strings.Split(raw, FormValueSep)
			if f.Type != "checkbox" && f.Type != "select" {
				parts = parts[:1] // one value per field; a repeated input keeps its first
			}
		} else {
			parts = []string{raw}
		}
		var kept []string
		bad := false
		for _, p := range parts {
			p = strings.TrimSpace(stripControl(strings.TrimSpace(strings.ToValidUTF8(p, "")), f.Type == "textarea"))
			if p == "" || slices.Contains(kept, p) {
				continue
			}
			if choice && len(f.Options) > 0 && fs.Variant == "code" && !slices.Contains(f.Options, p) {
				bad = true
			}
			kept = append(kept, p)
		}
		v := strings.Join(kept, sep)
		switch {
		case v == "":
			if f.Required {
				errs[f.Name] = FormRequired
			}
			continue
		case utf8.RuneCountInString(v) > f.Max && !multi:
			errs[f.Name] = FormTooLong
			continue
		}
		if bad {
			errs[f.Name] = FormInvalid
			continue
		}
		if fs.Variant == FormVariantCustom {
			if r := f.checkValue(v); r != "" {
				errs[f.Name] = r
				continue
			}
		}
		if f.Type == "email" {
			a, err := mail.ParseAddress(v)
			if err != nil || a.Name != "" || a.Address != v || !strings.Contains(v[strings.LastIndexByte(v, '@')+1:], ".") {
				errs[f.Name] = FormInvalid
				continue
			}
		}
		clean[f.Name] = v
	}
	return clean, errs
}

// InputErrors keys Validate's errs by the design's input names (a code form's fields name the
// Pursae field, Input the design's own input), so the form script marks the inputs the visitor
// sees; other keys (captcha) and builder forms come back as they are.
func (fs FormSchema) InputErrors(errs map[string]string) map[string]string {
	if len(errs) == 0 || fs.Variant != "code" {
		return errs
	}
	out := make(map[string]string, len(errs))
	for k, v := range errs {
		out[k] = v
	}
	for _, f := range fs.Fields {
		if v, ok := errs[f.Name]; ok && f.Input != "" && f.Input != f.Name {
			delete(out, f.Name)
			out[f.Input] = v
		}
	}
	return out
}

// stripControl removes control characters; single-line fields also lose CR/LF (header safety).
func stripControl(s string, multiline bool) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' && multiline {
			return r
		}
		if r == '\r' {
			if multiline {
				return -1
			}
			return ' '
		}
		if r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, s)
}
