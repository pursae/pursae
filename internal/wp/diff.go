package wp

import (
	"html"
	"strings"
	"unicode"
)

// TextDiff is wp_text_diff() with show_split_view: a side-by-side table of the lines that differ
// between left and right, using WP_Text_Diff_Renderer_Table's markup (table.diff with
// td.diff-deletedline / td.diff-addedline / td.diff-context cells and <del>/<ins> word
// highlights). It returns "" when the two texts are the same, like WordPress.
func TextDiff(left, right string) string {
	lineEndings := strings.NewReplacer("\r\n", "\n", "\r", "\n")
	left = lineEndings.Replace(left)
	right = lineEndings.Replace(right)
	if left == right {
		return ""
	}
	a, b := splitLines(left), splitLines(right)
	var sb strings.Builder
	sb.WriteString("<table class=\"diff is-split-view\">\n<tbody>\n")
	var del, ins []string
	flush := func() {
		writeChanged(&sb, del, ins)
		del, ins = nil, nil
	}
	for _, op := range diffLines(a, b) {
		switch op.kind {
		case diffEqual:
			flush()
			cell := "<td class=\"diff-context\"><span class=\"screen-reader-text\">Unchanged: </span>" + html.EscapeString(op.text) + "</td>"
			sb.WriteString("<tr>" + cell + cell + "</tr>\n")
		case diffDelete:
			del = append(del, op.text)
		case diffInsert:
			ins = append(ins, op.text)
		}
	}
	flush()
	sb.WriteString("</tbody>\n</table>")
	return sb.String()
}

// writeChanged prints a block of deleted and added lines. Lines are paired up like the renderer's
// _changed(): a deleted line beside an added one, with the words that differ wrapped in <del>/<ins>
// when the two lines are similar enough; leftover lines print alone with an empty cell beside them.
func writeChanged(sb *strings.Builder, del, ins []string) {
	n := min(len(del), len(ins))
	for i := 0; i < n; i++ {
		l, r := inlineDiff(del[i], ins[i])
		sb.WriteString("<tr><td class=\"diff-deletedline\"><span aria-hidden=\"true\" class=\"dashicons dashicons-minus\"></span><span class=\"screen-reader-text\">Deleted: </span>" + l +
			"</td><td class=\"diff-addedline\"><span aria-hidden=\"true\" class=\"dashicons dashicons-plus\"></span><span class=\"screen-reader-text\">Added: </span>" + r + "</td></tr>\n")
	}
	for _, line := range del[n:] {
		sb.WriteString("<tr><td class=\"diff-deletedline\"><span aria-hidden=\"true\" class=\"dashicons dashicons-minus\"></span><span class=\"screen-reader-text\">Deleted: </span>" +
			html.EscapeString(line) + "</td><td>&nbsp;</td></tr>\n")
	}
	for _, line := range ins[n:] {
		sb.WriteString("<tr><td>&nbsp;</td><td class=\"diff-addedline\"><span aria-hidden=\"true\" class=\"dashicons dashicons-plus\"></span><span class=\"screen-reader-text\">Added: </span>" +
			html.EscapeString(line) + "</td></tr>\n")
	}
}

// inlineDiff returns the two lines escaped, with differing words wrapped in <del> and <ins>.
// When more than the renderer's threshold of the words changed the lines print without marks.
func inlineDiff(left, right string) (string, string) {
	lw, rw := splitWords(left), splitWords(right)
	ops := diffLines(lw, rw)
	changed := 0
	for _, op := range ops {
		if op.kind != diffEqual {
			changed++
		}
	}
	if len(lw)+len(rw) == 0 || float64(changed)/float64(len(lw)+len(rw)) > 0.6 {
		return html.EscapeString(left), html.EscapeString(right)
	}
	var l, r strings.Builder
	for _, op := range ops {
		switch op.kind {
		case diffEqual:
			l.WriteString(html.EscapeString(op.text))
			r.WriteString(html.EscapeString(op.text))
		case diffDelete:
			l.WriteString("<del>" + html.EscapeString(op.text) + "</del>")
		case diffInsert:
			r.WriteString("<ins>" + html.EscapeString(op.text) + "</ins>")
		}
	}
	return l.String(), r.String()
}

type diffKind int

const (
	diffEqual diffKind = iota
	diffDelete
	diffInsert
)

type diffOp struct {
	kind diffKind
	text string
}

// diffMaxCells bounds the LCS table of diffLines (rows × columns after the common prefix and suffix
// are trimmed). Past it the differing middle prints as deleted then added, so a large one-line
// post (a table block, imported page-builder markup) cannot make the revisions screen allocate
// memory in the square of its size.
const diffMaxCells = 4_000_000

// diffLines is a longest-common-subsequence diff of two string slices.
func diffLines(a, b []string) []diffOp {
	var ops []diffOp
	// The common prefix and suffix are equal runs: only the middle needs the table.
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	for _, t := range a[:pre] {
		ops = append(ops, diffOp{diffEqual, t})
	}
	ops = append(ops, diffMiddle(a[pre:len(a)-suf], b[pre:len(b)-suf])...)
	for _, t := range a[len(a)-suf:] {
		ops = append(ops, diffOp{diffEqual, t})
	}
	return ops
}

// diffMiddle is the LCS diff of what is left once the common ends are trimmed.
func diffMiddle(a, b []string) []diffOp {
	n, m := len(a), len(b)
	var ops []diffOp
	if n == 0 || m == 0 || (n+1)*(m+1) > diffMaxCells {
		for _, t := range a {
			ops = append(ops, diffOp{diffDelete, t})
		}
		for _, t := range b {
			ops = append(ops, diffOp{diffInsert, t})
		}
		return ops
	}
	// lcs[i*(m+1)+j] = length of the LCS of a[i:] and b[j:].
	w := m + 1
	lcs := make([]int32, (n+1)*w)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i*w+j] = lcs[(i+1)*w+j+1] + 1
			} else {
				lcs[i*w+j] = max(lcs[(i+1)*w+j], lcs[i*w+j+1])
			}
		}
	}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, diffOp{diffEqual, a[i]})
			i++
			j++
		case lcs[(i+1)*w+j] >= lcs[i*w+j+1]:
			ops = append(ops, diffOp{diffDelete, a[i]})
			i++
		default:
			ops = append(ops, diffOp{diffInsert, b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{diffDelete, a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{diffInsert, b[j]})
	}
	return ops
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// splitWords splits a line into words and the whitespace between them, keeping both so the
// pieces concatenate back to the line.
func splitWords(s string) []string {
	var out []string
	start := 0
	inSpace := false
	for i, r := range s {
		sp := unicode.IsSpace(r)
		if i > 0 && sp != inSpace {
			out = append(out, s[start:i])
			start = i
		}
		inSpace = sp
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}
