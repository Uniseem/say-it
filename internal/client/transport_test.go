package client

import (
	"bytes"
	"context"
	. "github.com/Uniseem/say-it/internal/protocol"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFullReplayAfterDisconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	expected := bytes.Repeat([]byte{99, 120, 87, 6}, 2400000)
	start := Start{ID: "one", Mode: "dictate", Format: "纯文本", Style: "自然"}
	ack := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, e := websocket.Accept(w, r, nil)
		if e != nil {
			t.Error(e)
			return
		}
		defer ws.CloseNow()
		ws.SetReadLimit(128 << 10)
		var s Start
		if wsjson.Read(ctx, ws, &s) != nil || s.ID != start.ID {
			t.Error("session identity")
			return
		}
		if !s.File {
			_, b, e := ws.Read(ctx)
			if e != nil || !bytes.Equal(b, expected[:3200]) {
				t.Error("unexpected head")
			}
			ws.CloseNow()
			close(ack)
			return
		}
		var recovered []byte
		for {
			kind, b, e := ws.Read(ctx)
			if e != nil {
				t.Error(e)
				return
			}
			if kind == websocket.MessageText {
				break
			}
			recovered = append(recovered, b...)
		}
		if !bytes.Equal(recovered, expected) {
			t.Error("missing, repeated or reordered frames")
		}
		wsjson.Write(ctx, ws, Event{Kind: "result", Text: "ok"})
	}))
	defer server.Close()
	frames := make(chan []byte, 8)
	frames <- expected[:3200]
	go func() {
		defer close(frames)
		select {
		case <-ack:
		case <-ctx.Done():
			return
		}
		for i := 3200; i < len(expected); i += 3200 {
			select {
			case frames <- expected[i : i+3200]:
			case <-ctx.Done():
				return
			}
		}
	}()
	var result string
	Client{URL: server.URL}.Record(ctx, start, frames, nil, nil, nil, func(e Event) {
		if e.Kind == "result" {
			result += e.Text
		}
	})
	if result != "ok" {
		t.Fatal("expected one successful result", result, ctx.Err())
	}
}

func TestCancelClosesUpstream(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	ended := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, e := websocket.Accept(w, r, nil)
		if e != nil {
			t.Error(e)
			return
		}
		defer ws.CloseNow()
		if _, _, e = ws.Read(ctx); e != nil {
			t.Error(e)
			return
		}
		wsjson.Write(ctx, ws, Event{Kind: "asr", Text: "in progress"})
		if _, _, e = ws.Read(t.Context()); e != nil {
			close(ended)
		}
	}))
	defer srv.Close()
	Client{URL: srv.URL}.Record(ctx, Start{}, make(chan []byte), nil, nil, nil, func(ev Event) {
		if ev.Kind == "asr" {
			cancel()
		} else {
			t.Error("late event", ev.Kind)
		}
	})
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Fatal("canceled client left connection open")
	}
}

func TestQuietAndEmptyInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		fn   func(int) int
		want bool
	}{
		{"silence", func(int) int { return 0 }, false},
		{"offset", func(int) int { return -512 }, false},
		{"click", func(i int) int {
			if i == 1 {
				return 30000
			}
			return 0
		}, false},
		{"quiet", func(i int) int { return (i%64 - 32) * 5 }, true},
		{"quiet inverted", func(i int) int { return (32 - i%64) * 5 }, true},
	} {
		b := make([]byte, 32000)
		for i := 0; i < len(b); i += 2 {
			v := uint16(tc.fn(i / 2))
			b[i] = byte(v)
			b[i+1] = byte(v >> 8)
		}
		if voice(b) != tc.want {
			t.Error(tc.name)
		}
	}
}
