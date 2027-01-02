package asr

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"github.com/mewkiz/flac"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBoundedLosslessSegments(t *testing.T) {
	p := make([]byte, Max)
	for i := range p {
		p[i] = byte(i * 17)
	}
	chunks := Parts(p, Segment)
	if len(chunks) < 6 || !bytes.Equal(bytes.Join(chunks, nil), p) {
		t.Fatal("lost samples")
	}
	for _, chunk := range chunks {
		b, e := Encode(chunk)
		if e != nil {
			t.Fatal(e)
		}
		stream, e := flac.New(bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		n := 0
		for {
			f, e := stream.ParseNext()
			if e == io.EOF {
				break
			}
			if e != nil {
				t.Fatal(e)
			}
			for _, v := range f.Subframes[0].Samples {
				if int16(v) != int16(binary.LittleEndian.Uint16(chunk[n:])) {
					t.Fatal("corrupt PCM")
				}
				n += 2
			}
		}
		if n != len(chunk) {
			t.Fatal(n, len(chunk))
		}
	}
}

// This test is opt-in because both speech synthesis and recognition are metered.
func TestBailian(t *testing.T) {
	key := os.Getenv("SAYIT_LIVE_KEY")
	if key == "" {
		t.Skip("no live test credential")
	}
	q := New(Config{Key: key})
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	input, _ := json.Marshal(M{"model": "qwen3-tts-flash", "input": M{"voice": "Cherry", "language_type": "Chinese", "text": "你好，明天下午三点开会，哦不对，改成四点。"}})
	var original []byte
	e := Events(ctx, q.FileURL, key, input, func(d []byte) error {
		var a struct {
			Output struct{ Audio struct{ Data string } }
		}
		if e := json.Unmarshal(d, &a); e != nil {
			return e
		}
		b, e := base64.StdEncoding.DecodeString(a.Output.Audio.Data)
		original = append(original, b...)
		return e
	})
	if e != nil || len(original) < 10000 {
		t.Fatal(e, len(original))
	}
	pcm := make([]byte, 0, len(original))
	for i := 0; i+5 < len(original); i += 6 {
		pcm = append(pcm, original[i:i+2]...)
		pcm = append(pcm, original[i+4:i+6]...)
	}
	start := time.Now()
	updates := 0
	notify := func(s string, f bool) {
		if updates == 0 {
			t.Log("first", time.Since(start))
		}
		updates++
	}
	file, e := q.Recover(ctx, pcm, notify)
	if e != nil {
		t.Fatal(e)
	}
	t.Log("file", file, time.Since(start))
	ch := make(chan []byte)
	go func() {
		defer close(ch)
		for len(pcm) > 0 {
			n := min(len(pcm), 3200)
			select {
			case ch <- pcm[:n]:
			case <-ctx.Done():
				return
			}
			pcm = pcm[n:]
			time.Sleep(100 * time.Millisecond)
		}
	}()
	updates = 0
	start = time.Now()
	live, e := q.Stream(ctx, ch, notify)
	t.Log("live", live, updates)
	if e != nil || !strings.Contains(live, "开会") || !strings.Contains(file, "开会") {
		t.Fatal("missing speech", e)
	}
}

func TestRecoverShorterRetry(t *testing.T) {
	var n atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch n.Add(1) {
		case 1:
			w.WriteHeader(400)
		case 2:
			io.WriteString(w, `{"text":"first"}`)
		case 3:
			io.WriteString(w, `{"text":"last"}`)
		default:
			t.Error("unexpected additional part")
		}
	}))
	defer ts.Close()
	q := New(Config{FileURL: ts.URL})
	got, e := q.Recover(t.Context(), bytes.Repeat([]byte{1}, 50*Second), func(string, bool) {})
	if e != nil || got != "firstlast" || n.Load() != 3 {
		t.Fatal(got, e, n.Load())
	}
}

func TestFileSilenceProbe(t *testing.T) {
	const empty = `{"code":"CLIENT_ERROR","message":"ASR_RESPONSE_HAVE_NO_WORDS"}`
	for _, tc := range []struct {
		name, body string
		pcm        []byte
		want       error
	}{
		{"silent SSE", "event: error\ndata: " + empty + "\n\n", make([]byte, Second), nil},
		{"silent JSON", empty, make([]byte, Second), nil},
		{"voiced", empty, bytes.Repeat([]byte{8}, Second), ErrIncomplete},
		{"overdue", `{"code":"Arrearage","message":"private detail"}`, make([]byte, 15*Second), ErrArrearage},
		{"bad request", `{"code":"CLIENT_ERROR","message":"invalid audio"}`, make([]byte, Second), ProviderStatus(400)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
				io.WriteString(w, tc.body)
			}))
			defer ts.Close()
			text, err := (New(Config{FileURL: ts.URL})).Recover(t.Context(), tc.pcm, func(string, bool) { t.Error("unexpected partial") })
			if text != "" || err != tc.want {
				t.Fatalf("got %q, %v, want empty text and %v", text, err, tc.want)
			}
		})
	}
}

func TestSilentSentenceSequence(t *testing.T) {
	var r recognition
	var got []string
	update := func(s string, final bool) {
		if final {
			got = append(got, s)
		}
	}
	for _, x := range []struct {
		id   int
		word string
		end  bool
	}{
		{1, "", false}, {1, "", true}, {2, "明", false}, {2, "明天", true}, {2, "明天", true}, {3, "", true}, {4, "开会", true}, {5, "", true},
	} {
		if e := r.apply(x.id, x.word, x.end, update); e != nil {
			t.Fatal(e)
		}
	}
	if strings.Join(got, "/") != "明天/明天开会" || r.pending || r.last != 5 {
		t.Fatal(r, got)
	}
	if r.apply(7, "遗漏", true, update) == nil {
		t.Fatal("true gaps must still fail")
	}
	if e := r.apply(6, "部分", false, update); e != nil || !r.pending {
		t.Fatal(e)
	}
	if r.apply(6, "", true, update) == nil {
		t.Fatal("unconfirmed provisional text")
	}
}

func TestNoTinyFinalRequest(t *testing.T) {
	for _, n := range []int{Segment + 2, Segment + Second/20, 2*Segment + 2, Max - 2} {
		p := make([]byte, n)
		parts := Parts(p, Segment)
		if !bytes.Equal(bytes.Join(parts, nil), p) {
			t.Fatal("lost audio")
		}
		for _, part := range parts {
			if len(part) < Second || len(part) > Segment {
				t.Fatal(n, len(part))
			}
		}
	}
}

func TestOverdueStopsSplitting(t *testing.T) {
	var attempts atomic.Int32
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, "data: {\"code\":\"Arrearage\",\"message\":\"private detail\"}\n")
	}))
	defer h.Close()
	_, err := (New(Config{FileURL: h.URL})).Recover(t.Context(), bytes.Repeat([]byte{8}, Segment), func(string, bool) { t.Error("unexpected text") })
	if err != ErrArrearage || attempts.Load() != 1 {
		t.Fatal(err, attempts.Load())
	}
}
