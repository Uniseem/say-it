package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	. "github.com/Uniseem/say-it/internal/protocol"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/mewkiz/flac"
)

func TestNativeReplay(t *testing.T) {
	binaryPath := os.Getenv("SAYIT_TEST_DESKTOP")
	if binaryPath == "" {
		t.Skip("set SAYIT_TEST_DESKTOP to the compiled macOS client")
	}
	for _, mode := range []string{"dictate", "edit", "recover", "cancel", "long", "quiet"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			pcm := bytes.Repeat([]byte{67, 24, 96, 17}, 8000)
			if mode == "long" {
				pcm = bytes.Repeat(pcm, 53)
			}
			if mode == "quiet" {
				clear(pcm)
			}
			start := Start{ID: "case", Mode: "dictate", Format: "纯文本", Style: "自然", File: mode == "long" || mode == "quiet"}
			if mode == "edit" {
				start.Mode = "edit"
				start.Selection = "Git tea"
			}
			var recovered bytes.Buffer
			var lock sync.Mutex
			calls, parts := 0, 0
			stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				key := "asr"
				switch r.URL.Path {
				case "/api/device", "/api/settings":
					key = "desktop"
				case "/chat/completions":
					key = "editor"
				}
				if r.Header.Get("Authorization") != "Bearer "+key {
					t.Error("wrong credentials")
					w.WriteHeader(403)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/device":
					fmt.Fprintf(w, `{"Models":{"ASRKey":"asr","LLMKey":"editor","Region":"cn-beijing","Workspace":"","Base":"http://%s/chat/completions/","Model":"alias","StreamURL":"ws://%s/live","FileURL":"http://%s/file","StreamModel":"test-live","FileModel":"test-file"},"Terms":[]}`, r.Host, r.Host, r.Host)
				case "/api/settings":
					json.NewEncoder(w).Encode(Settings{Language: "zh-Hans", Terms: []Term{{Word: "Gitea", Enabled: true}, {Word: "hidden"}}})
				case "/chat/completions":
					b, _ := io.ReadAll(r.Body)
					if !bytes.Contains(b, []byte("alias")) || !bytes.Contains(b, []byte("disabled")) || !bytes.Contains(b, []byte("Gitea")) || bytes.Contains(b, []byte("hidden")) || (mode == "edit") != bytes.Contains(b, []byte("selected_text")) {
						t.Error("editor input")
					}
					lock.Lock()
					calls++
					lock.Unlock()
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Gitea"},"finish_reason":"stop"}]}

data: [DONE]

`)
				case "/file":
					var body struct {
						Model string
						Input struct {
							Messages []struct {
								Content []struct {
									Audio struct{ Data string } `json:"input_audio"`
								}
							}
						}
					}
					if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
						t.Error(e)
						return
					}
					if body.Model != "test-file" {
						t.Error("wrong file model")
					}
					data, e := base64.StdEncoding.DecodeString(strings.TrimPrefix(body.Input.Messages[0].Content[0].Audio.Data, "data:audio/flac;base64,"))
					if e != nil {
						t.Error(e)
						return
					}
					f, e := flac.New(bytes.NewReader(data))
					if e != nil {
						t.Error(e)
						return
					}
					lock.Lock()
					defer lock.Unlock()
					parts++
					for {
						frame, e := f.ParseNext()
						if e == io.EOF {
							break
						}
						if e != nil {
							t.Error(e)
							return
						}
						for _, s := range frame.Subframes[0].Samples {
							binary.Write(&recovered, binary.LittleEndian, int16(s))
						}
					}
					fmt.Fprint(w, `{"text":"Git tea"}`)
				case "/live":
					ws, e := websocket.Accept(w, r, nil)
					if e != nil {
						return
					}
					defer ws.CloseNow()
					var msg map[string]any
					if wsjson.Read(ctx, ws, &msg) != nil {
						return
					}
					if payload, ok := msg["payload"].(map[string]any); !ok || payload["model"] != "test-live" {
						t.Error("wrong stream model")
					}
					if mode == "recover" {
						return
					}
					send := func(kind string, payload any) {
						wsjson.Write(ctx, ws, map[string]any{"header": map[string]string{"event": kind}, "payload": payload})
					}
					send("task-started", nil)
					var got []byte
					for {
						kind, b, e := ws.Read(ctx)
						if e != nil {
							return
						}
						if kind == websocket.MessageText {
							break
						}
						got = append(got, b...)
					}
					if mode == "cancel" {
						return
					}
					if !bytes.Equal(got, pcm) {
						t.Error("stream lost audio")
					}
					send("result-generated", map[string]any{"output": map[string]any{"sentence": map[string]any{"sentence_id": 1, "sentence_end": true, "text": "Git tea"}}})
					send("task-finished", nil)
				default:
					t.Errorf("unexpected route %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer stub.Close()
			req := Replay{URL: stub.URL, Token: "desktop", MockProvider: false, Start: start, Language: "zh-Hans", PCM: pcm}
			if mode == "cancel" {
				req.CancelMS = 100
				req.Realtime = true
			}
			b, _ := json.Marshal(req)
			cmd := exec.CommandContext(ctx, binaryPath, "--replay-stdin")
			cmd.Stdin = bytes.NewReader(append(b, 10))
			out, e := cmd.Output()
			var result ReplayResult
			if e != nil || json.Unmarshal(out, &result) != nil {
				t.Fatal(e)
			}
			lock.Lock()
			defer lock.Unlock()
			if mode == "quiet" || mode == "cancel" {
				if calls != 0 || result.Text != "" || result.Status != map[string]string{"quiet": "empty", "cancel": "cancel"}[mode] {
					t.Error(result)
				}
				return
			}
			if result.Status != "result" || result.Text != "Gitea" || calls != 1 || result.Recovered != (mode == "recover") {
				t.Error(result, calls)
			}
			if mode == "long" || mode == "recover" {
				if !bytes.Equal(pcm, recovered.Bytes()) || mode == "long" && parts < 2 {
					t.Error("lossy replay", parts, recovered.Len())
				}
			}
		})
	}
}
