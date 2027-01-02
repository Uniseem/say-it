package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Uniseem/say-it/internal/protocol"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// The production executable must preserve the complete recording across
// disconnects. The loopback peer never connects to a model provider.
func TestNativeReplay(t *testing.T) {
	executable := os.Getenv("SAYIT_TEST_DESKTOP")
	if executable == "" {
		t.Skip("set SAYIT_TEST_DESKTOP to the compiled macOS client")
	}
	for _, mode := range []string{"dictate", "edit", "recover", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			var replies, attempts atomic.Int32
			var cancelled atomic.Bool
			expected := bytes.Repeat([]byte{67, 24, 96, 17}, 8000)
			start := protocol.Start{ID: "case-" + mode, Mode: "dictate", Format: "纯文本", Style: "自然"}
			if mode == "edit" {
				start.Mode = "edit"
				start.Selection = "Git tea"
			}
			stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test" {
					t.Error("session missing")
					w.WriteHeader(401)
					return
				}
				if r.URL.Path == "/api/cancel" {
					cancelled.Store(true)
					w.Write([]byte("{}"))
					return
				}
				conn, e := websocket.Accept(w, r, nil)
				if e != nil {
					t.Error(e)
					return
				}
				defer conn.CloseNow()
				conn.SetReadLimit(128 << 10)
				var got protocol.Start
				if e = wsjson.Read(ctx, conn, &got); e != nil {
					if mode != "cancel" {
						t.Error(e)
					}
					return
				}
				attempt := attempts.Add(1)
				if got.ID != start.ID || got.Selection != start.Selection || got.Mode != start.Mode || got.File != (attempt == 2) {
					t.Errorf("unexpected session %+v", got)
					return
				}
				var pcm []byte
				for {
					kind, b, e := conn.Read(ctx)
					if e != nil {
						if mode != "cancel" {
							t.Error(e)
						}
						return
					}
					if mode == "recover" && attempt == 1 {
						return
					}
					if kind == websocket.MessageBinary {
						pcm = append(pcm, b...)
						continue
					}
					var event protocol.Event
					if json.Unmarshal(b, &event) != nil || event.Kind != "stop" {
						t.Error("missing stop")
						return
					}
					break
				}
				if !bytes.Equal(pcm, expected) {
					t.Errorf("corrupt recording: %d bytes", len(pcm))
					return
				}
				replies.Add(1)
				for _, v := range []protocol.Event{{Kind: "asr", Text: "预算八千"}, {Kind: "segment", Source: "预算八千", Text: "预算八千。"}, {Kind: "editing", Text: "预算八千，改为一万"}, {Kind: "preview", Text: "预算一万"}, {Kind: "result", Text: "预算一万元。"}} {
					if e = wsjson.Write(ctx, conn, v); e != nil {
						t.Error(e)
						return
					}
				}
			}))
			defer stub.Close()
			req := protocol.Replay{Start: start, URL: stub.URL, PCM: expected, Language: "zh-Hans", Token: "test", Realtime: mode == "recover" || mode == "cancel"}
			if mode == "cancel" {
				req.CancelMS = 250
			}
			b, _ := json.Marshal(req)
			cmd := exec.CommandContext(ctx, executable, "--replay-stdin")
			cmd.Stdin = bytes.NewReader(append(b, '\n'))
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var result protocol.ReplayResult
			if err = json.Unmarshal(out, &result); err != nil {
				t.Fatal(err)
			}
			if mode == "cancel" {
				if !cancelled.Load() || result.Status != "cancel" || replies.Load() != 0 {
					t.Errorf("cancel failed: %+v", result)
				}
			} else if replies.Load() != 1 || result.Text != "预算一万元。" || result.Recovered != (mode == "recover") || result.Segments != 1 || result.Previews != 1 {
				t.Errorf("unexpected replay result: %+v", result)
			}
		})
	}
}
