package server

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Uniseem/say-it/internal/asr"
	. "github.com/Uniseem/say-it/internal/protocol"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"net/http"
	"sync"
	"time"
)

type result struct {
	text string
	err  error
}

func (a *API) speech(w http.ResponseWriter, r *http.Request) {
	conn, e := websocket.Accept(w, r, nil)
	if e != nil {
		return
	}
	defer conn.CloseNow()
	ctx, stop := context.WithTimeout(r.Context(), 9*time.Minute)
	defer stop()
	conn.SetReadLimit(128 << 10)
	var s Start
	init, done := context.WithTimeout(ctx, 10*time.Second)
	e = wsjson.Read(init, conn, &s)
	done()
	if e != nil || s.Validate() != nil {
		return
	}
	var writeMu sync.Mutex
	publish := func(ev Event) {
		writeMu.Lock()
		defer writeMu.Unlock()
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if wsjson.Write(c, conn, ev) != nil {
			stop()
		}
	}
	send := func(kind, txt string) { publish(Event{Kind: kind, Text: txt}) }
	a.mu.Lock()
	if old, ok := a.pending[s.ID]; ok {
		a.mu.Unlock()
		send("result", old.Text)
		return
	}
	if len(a.active) > 0 {
		a.mu.Unlock()
		send("busy", "operation still active")
		return
	}
	cfg := a.models()
	v, exists := a.snapshots[s.ID]
	if !exists {
		v = a.settings()
		a.snapshots[s.ID] = v
	}
	a.active[s.ID] = stop
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.active, s.ID)
		a.mu.Unlock()
		time.AfterFunc(10*time.Minute, func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.active[s.ID] == nil {
				delete(a.snapshots, s.ID)
				delete(a.pending, s.ID)
			}
		})
	}()
	if cfg.ASRKey == "" || v.Language == "" {
		send("error", "请先在后台配置模型和主语言")
		return
	}
	q := asr.New(asr.Config{Key: cfg.ASRKey, Region: cfg.Region, Workspace: cfg.Workspace})
	frames := make(chan []byte, 64)
	changed := make(chan Start, 8)
	input := make(chan int, 1)
	go func() {
		finished, total := false, 0
		for {
			t, data, err := conn.Read(ctx)
			if err != nil {
				stop()
				return
			}
			if t == websocket.MessageBinary {
				total += len(data)
				if finished || total > asr.Max || len(data)%2 != 0 {
					stop()
					return
				}
				select {
				case frames <- data:
				case <-ctx.Done():
					return
				}
			} else {
				var ev Event
				if json.Unmarshal(data, &ev) != nil {
					stop()
					return
				}
				switch ev.Kind {
				case "stop":
					if finished {
						stop()
						return
					}
					finished = true
					input <- total
					close(frames)
				case "style":
					var opt Start
					if json.Unmarshal([]byte(ev.Text), &opt) != nil {
						stop()
						return
					}
					select {
					case changed <- opt:
					case <-ctx.Done():
						return
					}
				default:
					stop()
					return
				}
			}
		}
	}()
	stable := make(chan string, 64)
	final := make(chan result, 1)
	go func() {
		notify := func(txt string, committed bool) {
			send("asr", txt)
			if committed && !s.File && s.Mode == "dictate" {
				select {
				case stable <- txt:
				case <-ctx.Done():
				}
			}
		}
		var raw string
		var err error
		if s.File {
			var p []byte
			for {
				select {
				case b, ok := <-frames:
					if !ok {
						raw, err = q.Recover(ctx, p, notify)
						final <- result{raw, err}
						return
					}
					p = append(p, b...)
				case <-ctx.Done():
					return
				}
			}
		} else {
			raw, err = q.Stream(ctx, frames, notify)
		}
		final <- result{raw, err}
	}()
	var source, prior, latest, complete string
	var bytes int
	var edits <-chan result
	var cancel context.CancelFunc
	var base string
	options := s
	launch := func(raw string) {
		base = raw
		editCtx, end := context.WithCancel(ctx)
		cancel = end
		next := make(chan result, 1)
		edits = next
		go func(st Start, src, prev string) {
			answer, err := rewrite(editCtx, cfg, v, st, raw, src, prev, func(k, t string) {
				if editCtx.Err() == nil {
					send(k, t)
				}
			})
			next <- result{answer, err}
		}(options, source, prior)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case opt := <-changed:
			if cancel != nil {
				cancel()
			}
			edits = nil
			options.Style = opt.Style
			options.Format = opt.Format
			source = ""
			prior = ""
			if complete != "" {
				launch(complete)
			} else if latest != "" {
				launch(latest)
			}
		case raw := <-stable:
			if complete == "" {
				latest = raw
				if edits == nil {
					launch(raw)
				}
			}
		case f := <-final:
			if f.err != nil {
				if s.File {
					var status asr.ProviderStatus
					if errors.As(f.err, &status) || errors.Is(f.err, asr.ErrArrearage) {
						send("fileFailed", publicError(f.err))
					} else if errors.Is(f.err, asr.ErrIncomplete) {
						send("fileFailed", "没有听清完整内容，请重试")
					} else {
						send("fileFailed", "文件识别失败，请检查连接或模型权限")
					}
				} else {
					send("recover", "实时识别中断")
				}
				return
			}
			select {
			case bytes = <-input:
			case <-ctx.Done():
				return
			}
			if f.text == "" {
				send("empty", "没有识别到语音")
				return
			}
			complete = f.text
			latest = f.text
			send("editing", complete)
			if edits == nil {
				launch(complete)
			}
		case res := <-edits:
			cancel()
			edits = nil
			if res.err != nil {
				if complete == "" {
					continue
				}
				if base != complete {
					launch(complete)
					continue
				}
				send("retry", publicError(res.err))
				continue
			}
			source = base
			prior = res.text
			if complete == "" || source != complete {
				publish(Event{Kind: "segment", Text: prior, Source: source})
			}
			if latest != source {
				launch(latest)
				continue
			}
			if complete == "" {
				continue
			}
			if ctx.Err() != nil {
				return
			}
			a.mu.Lock()
			if ctx.Err() == nil {
				a.pending[s.ID] = Record{Start: options, Raw: complete, Text: prior, Rev: v.Rev, Duration: int64(bytes * 1000 / asr.Second)}
			}
			a.mu.Unlock()
			send("result", prior)
			return
		}
	}
}
