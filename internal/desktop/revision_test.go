//go:build darwin || windows

package desktop

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestRevision(t *testing.T) {
	got := changes("明天下午三点在上海开会", "明天下午四点在杭州开会", false)
	want := []change{{'=', "明天下午"}, {'-', "三"}, {'+', "四"}, {'=', "点在"}, {'-', "上海"}, {'+', "杭州"}, {'=', "开会"}}
	if !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
	got = changes("明天下午三点在上海开会", "明天下午四点", true)
	if got[len(got)-1] != (change{'?', "在上海开会"}) {
		t.Fatalf("pending words shown as removed: %+v", got)
	}
	for _, pair := range [][2]string{
		{"", "word"}, {"a", ""}, {"🧑🏽‍💻在上海", "👨‍👩‍👦在上海"}, {"cafe\u0301 now", "café soon"},
		{strings.Repeat("原文", 2000), strings.Repeat("替换", 2000)},
	} {
		var old, next strings.Builder
		for _, part := range changes(pair[0], pair[1], false) {
			if part.kind != '+' {
				old.WriteString(part.text)
			}
			if part.kind != '-' {
				next.WriteString(part.text)
			}
		}
		if old.String() != pair[0] || next.String() != pair[1] {
			t.Fatal("diff did not preserve text")
		}
	}
}
func TestOverlayDragAndSettle(t *testing.T) {
	a := app{stage: str("正在整理"), diffInfo: str(""), canLocal: ui.NewSignal(false), canRetry: ui.NewSignal(false), canCopy: ui.NewSignal(true), recording: ui.NewSignal(false), draft: ui.NewSignal(revision{}), style: str("自然"), format: str("纯文本"), wave: str(""), expand: str("展开"), styles: ui.NewSignalFunc([]string{"自然"}, slices.Equal[[]string])}
	tt := ui.NewTester(a.overlay, 560, 178)
	point := ui.Point{X: 60, Y: 28}
	if !tt.DragRegionAt(point) {
		t.Fatal("missing drag region")
	}
	tt.ClickAt(point)
	if tt.WindowDrags() != 1 {
		t.Fatal("title did not move the window")
	}
	for _, label := range []string{"关闭", "复制", "展开"} {
		btn, ok := tt.Find(label)
		if !ok || tt.DragRegionAt(btn.Center()) {
			t.Fatalf("drag region intercepted %s", label)
		}
	}
	r := &round{raw: "上海开会"}
	a.showFinal(r, "杭州开会")
	tt.Advance(400 * time.Millisecond)
	if _, ok := tt.Find("上海杭州开会"); !ok {
		t.Fatalf("missing change highlights: %v", tt.Texts())
	}
	if r.full != "杭州开会" {
		t.Fatal("display markup leaked into output")
	}
	a.showRevision(r, "", r.full, false, 0)
	tt.Advance(400 * time.Millisecond)
	if _, ok := tt.Find("杭州开会"); !ok {
		t.Fatalf("did not settle: %v", tt.Texts())
	}
}

func TestCorrectedPrefixSurvivesNewSpeech(t *testing.T) {
	r := round{acceptedSource: "周三开会。改成周四。", acceptedText: "周四开会。", raw: "周三开会。改成周四。带上资料。"}
	if got := r.transcript(); got != "周四开会。带上资料。" {
		t.Fatal(got)
	}
	r.raw = "另一条识别结果。"
	if got := r.transcript(); got != r.raw {
		t.Fatal(got)
	}
}
