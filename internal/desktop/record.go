//go:build darwin || windows

package desktop

import (
	"context"
	"encoding/binary"
	"fmt"
	"github.com/Uniseem/say-it/internal/client"
	. "github.com/Uniseem/say-it/internal/protocol"
	"github.com/egoist/mygo"
	"github.com/google/uuid"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func modelPath() string {
	if path := os.Getenv("SAYIT_MODELS"); path != "" {
		return path
	}
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	for _, path := range []string{filepath.Join(dir, "models"), filepath.Join(dir, "..", "Resources", "models")} {
		if _, e := os.Stat(path); e == nil {
			return path
		}
	}
	path, _ := filepath.Abs(".runtime/models")
	return path
}
func (a *app) styleID() string {
	name := a.style.Peek()
	for k, v := range a.settings.Styles {
		if v.Name == name {
			return k
		}
	}
	return name
}
func (a *app) trigger() {
	if a.pressed || !a.ready.Peek() {
		return
	}
	if a.round != nil && a.round.applied {
		a.close()
	}
	a.pressed = true
	a.ticker.Reset(32 * time.Millisecond)
	if a.round != nil {
		if !a.hold.Peek() {
			a.stop()
		}
		return
	}
	t := focus(true)
	if t.blocked {
		a.message.Set("此输入位置不允许录音")
		return
	}
	s := Start{ID: uuid.NewString(), Mode: "dictate", Style: a.styleID(), Format: a.format.Peek()}
	if t.has {
		s.Mode = "edit"
		s.Selection = t.text
	}
	if s.Validate() != nil {
		a.message.Set("选区超过 2000 字")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &round{Start: s, target: t, cancel: cancel, start: time.Now(), retry: make(chan struct{}, 1), opts: make(chan Start, 8)}
	samples := make(chan []byte, 6002)
	var mu sync.Mutex
	closed, total := false, 0
	stop, e := microphone(a.microphones[a.device.Peek()], func(b []byte) {
		mu.Lock()
		defer mu.Unlock()
		if closed || total >= 9600000 {
			return
		}
		b = b[:min(len(b), 9600000-total)]
		total += len(b)
		samples <- b
		var peak float64
		for i := 0; i+1 < len(b); i += 2 {
			peak = max(peak, math.Abs(float64(int16(binary.LittleEndian.Uint16(b[i:])))))
		}
		bar := []rune("▁▂▃▄▅▆▇█")[min(7, int(math.Sqrt(peak/20000)*8))]
		a.panel.Update(func() {
			if a.round == r && r.stopped.IsZero() {
				wave := append([]rune(a.wave.Peek()), bar)
				a.wave.Set(string(wave[max(0, len(wave)-12):]))
			}
		})
	})
	if e != nil {
		cancel()
		a.message.Set(e.Error())
		return
	}
	r.finish = sync.OnceFunc(func() { stop(); mu.Lock(); defer mu.Unlock(); closed = true; close(samples) })
	a.round = r
	a.recording.Set(true)
	a.canLocal.Set(false)
	a.canCopy.Set(false)
	a.canRetry.Set(false)
	a.stage.Set("正在聆听")
	a.draft.Set(revision{after: "请说话…"})
	a.diffInfo.Set("")
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	w, h := a.panel.Size()
	h = 178
	a.expand.Set("展开")
	a.wave.Set("")
	box := mygo.Rectangle{X: d.X + (d.Width-w)/2, Y: d.Y + d.Height - h - 82, Width: w, Height: h}
	if p := a.placement; p != nil && p.X >= d.X && p.X+w <= d.X+d.Width && p.Y >= d.Y && p.Y+h <= d.Y+d.Height {
		box.X = p.X
		box.Y = p.Y
	}
	a.panel.SetBounds(box)
	a.panel.ShowInactive()
	cl, lang := a.cl, a.settings.Language
	go func() {
		p, e := client.Load(modelPath(), lang)
		if e == nil {
			defer p.Close()
		} else {
			a.main.Update(func() { a.message.Set("本地预览不可用，请检查模型目录") })
		}
		cl.Record(ctx, s, samples, r.opts, r.retry, p, func(ev Event) {
			a.main.Update(func() {
				if a.round == r && r.result == "" {
					a.handle(r, ev)
				}
			})
		})
	}()
}
func (a *app) tick() {
	if a.pressed && !down(a.key) {
		a.pressed = false
		if a.round == nil {
			a.ticker.Reset(250 * time.Millisecond)
		}
		if a.hold.Peek() {
			a.stop()
		}
	}
	r := a.round
	if r == nil {
		if a.ready.Peek() && !a.busy && (a.pref.Peek() != a.settings.Preferences || languages[a.language.Peek()] != a.settings.Language) {
			if a.syncAfter.IsZero() {
				a.syncAfter = time.Now().Add(900 * time.Millisecond)
			} else if time.Now().After(a.syncAfter) {
				a.syncAfter = time.Time{}
				a.sync(true)
			}
		}
		return
	}
	if down("Escape") {
		a.dismiss()
		return
	}
	if !r.until.IsZero() && time.Now().After(r.until) {
		a.showRevision(r, "", r.full, false, 0)
		a.diffInfo.Set("")
	}
	if r.applied && time.Now().After(r.hideAt) {
		a.close()
		return
	}
	if r.result != "" {
		return
	}
	if r.stopped.IsZero() {
		n := int(time.Since(r.start).Seconds())
		if n >= 300 {
			a.stop()
			return
		}
		mode := "听写"
		if r.Mode == "edit" {
			mode = "修改选区"
		}
		if r.offline {
			mode = "断流 · 录完后恢复"
		}
		if n >= 270 {
			mode = fmt.Sprintf("剩余 %d 秒", 300-n)
		}
		a.stage.Set(fmt.Sprintf("●  %s   %02d:%02d", mode, n/60, n%60))
	} else if r.Mode == "dictate" && r.local != "" && (r.failed || time.Since(r.stopped) > 3*time.Second) {
		a.canLocal.Set(true)
	}
	if r.Style != a.styleID() || r.Format != a.format.Peek() {
		opt := r.Start
		opt.Style = a.styleID()
		opt.Format = a.format.Peek()
		select {
		case r.opts <- opt:
			r.Start = opt
			a.save()
		default:
		}
	}
}
func (a *app) stop() {
	r := a.round
	if r == nil || !r.stopped.IsZero() {
		return
	}
	r.stopped = time.Now()
	r.finish()
	a.recording.Set(false)
	a.wave.Set("")
	if r.Mode == "dictate" {
		r.target = focus(false)
	}
	a.stage.Set("正在识别…")
}

// The ASR stream always contains the raw prefix, even after the editor has
// replaced it. Only append the suffix that follows the accepted source.
func (r *round) transcript() string {
	if tail, ok := strings.CutPrefix(r.raw, r.acceptedSource); ok {
		return r.acceptedText + tail
	}
	return r.raw
}
func (a *app) handle(r *round, e Event) {
	switch e.Kind {
	case "local":
		r.local = e.Text
		if r.cloud != "" || r.local == "" {
			return
		}
	case "segment":
		before := r.transcript()
		r.acceptedSource, r.acceptedText = e.Source, e.Text
		r.cloud = r.transcript()
		a.showRevision(r, before, r.cloud, false, finalHold)
		return
	case "asr":
		r.raw = e.Text
		e.Text = r.transcript()
		r.cloud = e.Text
		if r.full != "" && !strings.HasPrefix(e.Text, r.full) && !strings.HasPrefix(r.full, e.Text) {
			a.showRevision(r, r.full, e.Text, false, interimHold)
			return
		}
		if !r.until.IsZero() && strings.HasPrefix(e.Text, r.full) {
			r.full = e.Text
			r.revision.after = e.Text
			a.draft.Set(r.revision)
			return
		}
	case "editing":
		r.raw = e.Text
		if r.Mode == "edit" {
			a.showRevision(r, "", r.Selection, false, 0)
		}
		a.stage.Set("正在整理…")
		return
	case "preview":
		r.cloud = e.Text
		from := r.transcript()
		if r.Mode == "edit" {
			from = r.Selection
		}
		a.showRevision(r, from, e.Text, true, 0)
		return
	case "offline":
		r.acceptedSource, r.acceptedText = "", ""
		r.cloud = ""
		r.offline = true
		a.message.Set(e.Text)
		return
	case "recovering":
		a.stage.Set(e.Text)
		return
	case "retry":
		a.canRetry.Set(true)
		r.failed = true
		a.stage.Set(e.Text)
		return
	case "error", "empty":
		a.stop()
		r.failed = true
		a.stage.Set(e.Text)
		return
	case "result":
		a.commit(r, e.Text, false)
		return
	default:
		return
	}
	a.showRevision(r, "", e.Text, false, 0)
}
func (a *app) useLocal() {
	r := a.round
	if r == nil || r.Mode != "dictate" || !a.canLocal.Peek() || r.result != "" {
		return
	}
	r.cancel()
	go a.cl.End(r.ID, "cancel")
	a.commit(r, r.local, true)
}
func (a *app) commit(r *round, text string, local bool) {
	if strings.TrimSpace(text) == "" {
		return
	}
	a.canLocal.Set(false)
	a.canRetry.Set(false)
	r.result = text
	a.showFinal(r, text)
	now := focus(r.Mode == "edit")
	if now.id == "" || now.blocked || now != r.target || r.Mode == "dictate" && now.has || !paste(text, a.main) {
		a.stage.Set("请复制到目标位置")
		a.canCopy.Set(true)
		if !local {
			go a.cl.End(r.ID, "copy")
		}
		return
	}
	if !local && r.Mode == "edit" {
		// A paste keystroke alone is insufficient evidence for dictionary learning.
		a.stage.Set("正在确认替换…")
		time.AfterFunc(180*time.Millisecond, func() {
			a.main.Update(func() {
				if a.round != r {
					return
				}
				after := focus(false)
				if after.blocked || after.id != now.id || after.has {
					go a.cl.End(r.ID, "copy")
					a.stage.Set("未确认替换，请检查选区")
					a.canCopy.Set(true)
					return
				}
				go a.cl.End(r.ID, "applied")
				a.pasted(r)
			})
		})
		return
	}
	if !local {
		go a.cl.End(r.ID, "applied")
	}
	a.pasted(r)
}
func paste(text string, w *mygo.Window) bool {
	cb := mygo.Clipboard
	formats := cb.Formats()
	before, err := cb.Read(formats...)
	if len(formats) > 0 && err != nil {
		return false
	}
	cb.WriteText(text)
	if cb.ReadText() != text {
		return false
	}
	pasteKeys()
	time.AfterFunc(450*time.Millisecond, func() {
		w.Update(func() {
			if cb.ReadText() == text {
				if len(formats) == 0 {
					cb.Clear()
				} else {
					cb.Write(before)
				}
			}
		})
	})
	return true
}
func (a *app) copyResult() {
	if r := a.round; r != nil && r.result != "" {
		mygo.Clipboard.WriteText(r.result)
		a.close()
	}
}
func (a *app) dismiss() {
	if r := a.round; r != nil {
		if !r.applied && (r.result == "" || !a.canCopy.Peek()) {
			go a.cl.End(r.ID, "cancel")
		}
		a.close()
	}
}
func (a *app) close() {
	r := a.round
	a.round = nil
	if !a.pressed {
		a.ticker.Reset(250 * time.Millisecond)
	}
	r.cancel()
	r.finish()
	bounds := a.panel.Bounds()
	if r.expanded {
		bounds.Y += bounds.Height - 178
	}
	a.placement = &bounds
	a.panel.Hide()
	a.draft.Set(revision{})
	a.save()
}

func (a *app) togglePanel() {
	r := a.round
	if r == nil {
		return
	}
	r.expanded = !r.expanded
	b := a.panel.Bounds()
	h := 178
	if r.expanded {
		h = 342
		a.expand.Set("收起")
	} else {
		a.expand.Set("展开")
	}
	b.Y += b.Height - h
	b.Height = h
	a.panel.SetBounds(b)
	r.revision.expanded = r.expanded
	a.draft.Set(r.revision)
}
