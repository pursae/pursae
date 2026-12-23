package server

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Dates and list values of WXR files: what WordPress keeps in its own two forms and Pursae in one.

const wxrDateLayout = "2006-01-02 15:04:05"

// wxrTime is the moment a dated row of the file means. The file has it twice: on the clock of the site it
// comes from, which nothing in the file names, and in GMT. The GMT value wins, so a post moved between
// time zones keeps its moment (it neither turns into a scheduled post nor goes out early). The local
// value, read on this site's clock, is for files without a usable GMT date: 0000-00-00 (drafts), or one that
// is further from the local date than any time zone is from GMT.
func wxrTime(local, gmt string, loc *time.Location) (time.Time, bool) {
	l, lerr := time.ParseInLocation(wxrDateLayout, strings.TrimSpace(local), loc)
	g, gerr := time.Parse(wxrDateLayout, strings.TrimSpace(gmt)) // 0000-00-00 does not parse
	if gerr == nil && g.Year() > 0 {
		if clock, err := time.Parse(wxrDateLayout, strings.TrimSpace(local)); err != nil || clock.Sub(g).Abs() <= 15*time.Hour {
			return g, true
		}
	}
	return l, lerr == nil
}

// wxrTimes are the moments an earlier import of the same file may have given an item: t, and the local
// date on this site's clock (what releases before 0.9 stored), so importing a file again finds the post.
func wxrTimes(it *wxrItem, t time.Time, loc *time.Location) []time.Time {
	out := []time.Time{t}
	if l, err := time.ParseInLocation(wxrDateLayout, strings.TrimSpace(it.PostDate), loc); err == nil && !l.Equal(t) {
		out = append(out, l)
	}
	return out
}

// wxrZoneOffset is how far the clock of the file's site is from GMT at an item's date; ok is false when the
// item does not tell.
func wxrZoneOffset(it *wxrItem) (time.Duration, time.Time, bool) {
	l, lerr := time.Parse(wxrDateLayout, strings.TrimSpace(it.PostDate))
	g, gerr := time.Parse(wxrDateLayout, strings.TrimSpace(it.PostDateGMT))
	if lerr != nil || gerr != nil || g.Year() <= 0 || l.Sub(g).Abs() > 15*time.Hour {
		return 0, g, false
	}
	return l.Sub(g), g, true
}

// wxrZoneName writes an offset as Settings › General lists them: "UTC+3", "UTC-3:30", "UTC".
func wxrZoneName(d time.Duration) string {
	if d == 0 {
		return "UTC"
	}
	sign, m := "+", int(d.Minutes())
	if m < 0 {
		sign, m = "-", -m
	}
	if m%60 != 0 {
		return fmt.Sprintf("UTC%s%d:%02d", sign, m/60, m%60)
	}
	return fmt.Sprintf("UTC%s%d", sign, m/60)
}

// wxrMetaValue is maybe_unserialize() of a meta value: a serialized PHP array becomes a list or a map, the way
// Pursae keeps such values (Custom Fields' check boxes, a contact form's mail). Everything else stays text,
// also an array with objects in it, which has no other form here.
func wxrMetaValue(v string) any {
	if !strings.HasPrefix(v, "a:") {
		return v
	}
	r := &phpReader{s: v}
	parsed, err := r.value(0)
	if err != nil || r.objects || r.i != len(v) {
		return v
	}
	out, ok := phpPlain(parsed)
	if !ok {
		return v
	}
	return out
}

// wxrMetaLists applies wxrMetaValue to the meta of an imported post. The rows of other SEO plugins stay as
// they came: Pursae SEO reads them in their own form.
func wxrMetaLists(meta map[string]any) {
	for k, v := range meta {
		if s, ok := v.(string); ok && !strings.HasPrefix(k, "_yoast_") && !strings.HasPrefix(k, "rank_math_") {
			meta[k] = wxrMetaValue(s)
		}
	}
}

// phpPlain turns a read PHP value into the types of a JSON column; ok is false for what JSON cannot hold.
func phpPlain(v any) (any, bool) {
	switch t := v.(type) {
	case int64:
		if t > 1<<53 || t < -(1<<53) { // JSON numbers are floats
			return strconv.FormatInt(t, 10), true
		}
		return t, true
	case float64:
		return t, !math.IsNaN(t) && !math.IsInf(t, 0)
	case *phpArray:
		list := true
		for i, k := range t.Keys {
			if n, ok := k.(int64); !ok || n != int64(i) {
				list = false
				break
			}
		}
		if list {
			out := make([]any, len(t.Vals))
			for i, x := range t.Vals {
				p, ok := phpPlain(x)
				if !ok {
					return nil, false
				}
				out[i] = p
			}
			return out, true
		}
		out := make(map[string]any, len(t.Keys))
		for i, k := range t.Keys {
			p, ok := phpPlain(t.Vals[i])
			if !ok {
				return nil, false
			}
			out[phpString(k)] = p
		}
		return out, true
	}
	return v, true
}

// phpMaybeSerialize is maybe_serialize(): a meta value as WordPress stores and exports it, lists and maps in
// PHP's serialize() form.
func phpMaybeSerialize(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool, float64, float32, int, int64:
		return phpScalar(t)
	}
	var b strings.Builder
	phpSerialize(&b, v)
	return b.String()
}

// phpScalar is a number or a boolean as PHP prints it.
func phpScalar(v any) string {
	switch t := v.(type) {
	case bool:
		if t {
			return "1"
		}
		return ""
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func phpSerialize(b *strings.Builder, v any) {
	switch t := v.(type) {
	case nil:
		b.WriteString("N;")
	case bool:
		fmt.Fprintf(b, "b:%d;", map[bool]int{true: 1}[t])
	case int, int64:
		fmt.Fprintf(b, "i:%d;", t)
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1<<53 {
			fmt.Fprintf(b, "i:%d;", int64(t))
			return
		}
		b.WriteString("d:" + strconv.FormatFloat(t, 'G', -1, 64) + ";")
	case []string:
		phpSerializeList(b, len(t), func(i int) any { return t[i] })
	case []any:
		phpSerializeList(b, len(t), func(i int) any { return t[i] })
	case map[string]any:
		fmt.Fprintf(b, "a:%d:{", len(t))
		for _, k := range slices.Sorted(maps.Keys(t)) {
			if n, err := strconv.ParseInt(k, 10, 64); err == nil && strconv.FormatInt(n, 10) == k { // PHP makes such keys numbers
				fmt.Fprintf(b, "i:%d;", n)
			} else {
				phpSerialize(b, k)
			}
			phpSerialize(b, t[k])
		}
		b.WriteString("}")
	default:
		str := fmt.Sprint(v)
		fmt.Fprintf(b, "s:%d:\"%s\";", len(str), str)
	}
}

func phpSerializeList(b *strings.Builder, n int, at func(int) any) {
	fmt.Fprintf(b, "a:%d:{", n)
	for i := range n {
		fmt.Fprintf(b, "i:%d;", i)
		phpSerialize(b, at(i))
	}
	b.WriteString("}")
}
