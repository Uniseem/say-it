//go:build darwin || windows

package desktop

import (
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/rivo/uniseg"
	"strings"
	"time"
)

type revision struct {
	before, after     string
	partial, expanded bool
}
type change struct {
	kind byte
	text string
}

func clusters(text string) []string {
	g := uniseg.NewGraphemes(text)
	var list []string
	for g.Next() {
		list = append(list, g.Str())
	}
	return list
}

// Match grapheme clusters, keeping a pending suffix out of streaming deletions.
func changes(before, after string, partial bool) []change {
	x, y := clusters(before), clusters(after)
	var out []change
	push := func(kind byte, text string) {
		if text == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].kind == kind {
			out[n-1].text += text
		} else {
			out = append(out, change{kind, text})
		}
	}
	start := 0
	for start < len(x) && start < len(y) && x[start] == y[start] {
		start++
	}
	push('=', strings.Join(x[:start], ""))
	x = x[start:]
	y = y[start:]
	end := 0
	for !partial && end < len(x) && end < len(y) && x[len(x)-1-end] == y[len(y)-1-end] {
		end++
	}
	tail := strings.Join(x[len(x)-end:], "")
	x = x[:len(x)-end]
	y = y[:len(y)-end]
	// Bound UI work when rewriting a large selection or a five-minute transcript.
	if len(x) == 0 || len(y) == 0 || len(x)*len(y) > 65536 {
		if partial && len(x) > 0 {
			push('+', strings.Join(y, ""))
			push('?', strings.Join(x[min(len(x), len(y)):], ""))
		} else {
			push('-', strings.Join(x, ""))
			push('+', strings.Join(y, ""))
		}
		push('=', tail)
		return out
	}
	cols := len(y) + 1
	d := make([]uint16, (len(x)+1)*cols)
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			k := i*cols + j
			if x[i] == y[j] {
				d[k] = 1 + d[k+cols+1]
			} else {
				d[k] = max(d[k+cols], d[k+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(x) || j < len(y) {
		k := i*cols + j
		switch {
		case i < len(x) && j < len(y) && x[i] == y[j]:
			push('=', x[i])
			i++
			j++
		case partial && (j == len(y) || d[k] == 0):
			n := min(len(x)-i, len(y)-j)
			push('-', strings.Join(x[i:i+n], ""))
			push('+', strings.Join(y[j:], ""))
			push('?', strings.Join(x[i+n:], ""))
			return out
		case j == len(y) || i < len(x) && d[k+cols] >= d[k+1]:
			push('-', x[i])
			i++
		default:
			push('+', y[j])
			j++
		}
	}
	push('=', tail)
	return out
}

var (
	removed = s.Of(s.TextColor(s.Hex("#FFAAA8")), s.Background(s.Hex("#593038")), s.Strikethrough(true), s.Radius(3))
	added   = s.Of(s.TextColor(s.Hex("#93F6C4")), s.Background(s.Hex("#164B3C")), s.FontWeight(s.Bold), s.Radius(3))
	waiting = s.Of(s.TextColor(s.Hex("#A3A7AF")))
	morph   = ui.ContentTransition{Morph: true, Animation: ui.Animation{Duration: transitionTime, Ease: ui.CubicBezier(0.22, 0.05, 0.14, 1), Oklab: true}}
)

func (v revision) spans() []ui.Span {
	if v.before == "" || v.before == v.after {
		return []ui.Span{{Text: visibleText(v.after, v.expanded)}}
	}
	runs := changes(v.before, v.after, v.partial)
	var spans []ui.Span
	remaining := 64
	for _, r := range runs {
		text := r.text
		if !v.expanded {
			g := clusters(text)
			if r.kind == '=' && len(g) > 20 {
				if len(spans) == 0 {
					text = "…" + strings.Join(g[len(g)-10:], "")
				} else {
					text = strings.Join(g[:8], "") + "…" + strings.Join(g[len(g)-6:], "")
				}
				g = clusters(text)
			}
			if len(g) > remaining {
				text = strings.Join(g[:remaining], "") + "…"
			}
			remaining -= len(g)
		}
		span := ui.Span{Text: text}
		switch r.kind {
		case '-':
			span.Style = removed
		case '+':
			span.Style = added
		case '?':
			span.Style = waiting
		}
		spans = append(spans, span)
		if !v.expanded && remaining <= 0 {
			break
		}
	}
	return spans
}
func visibleText(text string, expanded bool) string {
	if expanded {
		return text
	}
	g := clusters(text)
	if len(g) > compactLimit {
		return "…" + strings.Join(g[len(g)-compactLimit:], "")
	}
	return text
}

const (
	compactLimit   = 50
	transitionTime = 175 * time.Millisecond
	interimHold    = 420 * time.Millisecond
	finalHold      = 720 * time.Millisecond
)

func (a *app) showRevision(r *round, from, to string, partial bool, hold time.Duration) {
	r.full = to
	r.revision = revision{before: from, after: to, partial: partial, expanded: r.expanded}
	r.until = time.Time{}
	if from != "" && from != to && hold > 0 {
		r.until = time.Now().Add(hold)
	}
	a.draft.Set(r.revision)
}
func (a *app) showFinal(r *round, text string) {
	from := r.transcript()
	if r.Mode == "edit" {
		from = r.Selection
	}
	if from == "" {
		from = r.full
	}
	a.showRevision(r, from, text, false, finalHold)
	if from != "" && from != text {
		var plus, minus int
		for _, c := range changes(from, text, false) {
			switch c.kind {
			case '+':
				plus += uniseg.GraphemeClusterCount(c.text)
			case '-':
				minus += uniseg.GraphemeClusterCount(c.text)
			}
		}
		a.diffInfo.Set(fmt.Sprintf("−%d   +%d", minus, plus))
	}
}

func (a *app) pasted(r *round) {
	if r.until.IsZero() {
		a.close()
		return
	}
	r.applied = true
	a.stage.Set("已插入")
	r.hideAt = r.until.Add(transitionTime + 40*time.Millisecond)
}
