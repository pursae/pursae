package server

import (
	"io"
	"mime"
	"mime/multipart"
	"path/filepath"
	"slices"
	"strings"

	"wpgo/internal/mail"
	"wpgo/internal/webbuilder"
)

// Uploads of a custom form's file fields. They are checked, attached to the notification email and
// not kept on the site: the stored submission holds the file names only.

// wbFormHasFiles reports whether the form takes uploads.
func wbFormHasFiles(schema webbuilder.FormSchema) bool {
	return slices.ContainsFunc(schema.Fields, func(f webbuilder.FormField) bool { return f.Type == "file" })
}

// wbFormFiles checks the uploads of schema's visible file fields. File names go into clean, reasons
// into errs.
func wbFormFiles(schema webbuilder.FormSchema, mf *multipart.Form, clean, errs map[string]string) []mail.Attachment {
	var out []mail.Attachment
	total := 0
	for _, f := range schema.Fields {
		if f.Type != "file" || !f.Shown(clean) {
			continue
		}
		var fh *multipart.FileHeader
		if mf != nil && len(mf.File[f.Name]) > 0 && mf.File[f.Name][0].Filename != "" {
			fh = mf.File[f.Name][0]
		}
		if fh == nil {
			if f.Required {
				errs[f.Name] = webbuilder.FormRequired
			}
			continue
		}
		name := gfSanitizeFileName(fh.Filename)
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
		if !slices.Contains(f.Accept, ext) {
			errs[f.Name] = webbuilder.FormInvalid
			continue
		}
		file, err := fh.Open()
		if err != nil {
			errs[f.Name] = webbuilder.FormInvalid
			continue
		}
		data, err := io.ReadAll(io.LimitReader(file, webbuilder.FormFilesMax+1))
		file.Close()
		if total += len(data); err == nil && total > webbuilder.FormFilesMax {
			errs[f.Name] = webbuilder.FormTooLarge
			continue
		}
		if err != nil || !gfSniffMatches(ext, data) {
			errs[f.Name] = webbuilder.FormInvalid
			continue
		}
		ct := mime.TypeByExtension("." + ext)
		if ct == "" {
			ct = "application/octet-stream"
		}
		out = append(out, mail.Attachment{Name: gfAntiscript(name), ContentType: ct, Data: data})
		clean[f.Name] = name
	}
	return out
}
