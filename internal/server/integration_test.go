package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/Uniseem/say-it/internal/asr"
	"github.com/Uniseem/say-it/internal/client"
	. "github.com/Uniseem/say-it/internal/protocol"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLiveSession(t *testing.T) {
	key := os.Getenv("SAYIT_LIVE_KEY")
	if key == "" {
		t.Skip("set the optional live test key for synthetic audio")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	a, e := New(t.TempDir(), http.NotFoundHandler())
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	c := a.models()
	c.ASRKey = key
	c.LLMKey = key
	if e = a.set("models", c); e != nil {
		t.Fatal(e)
	}
	v := a.settings()
	v.Language = "zh-Hans"
	if e = a.save(v, nil); e != nil {
		t.Fatal(e)
	}
	a.tokens["test"] = time.Now().Add(time.Minute * 3)
	var interrupt atomic.Bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/speech" && interrupt.Swap(false) {
			sub, stop := context.WithTimeout(r.Context(), 1600*time.Millisecond)
			defer stop()
			r = r.WithContext(sub)
		}
		a.ServeHTTP(w, r)
	}))
	defer ts.Close()
	cl := client.Client{URL: ts.URL, Token: "test"}
	p, e := client.Load("../../.runtime/models", "zh-Hans")
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	pcm := synthesize(t, ctx, key, "明天下午三点开会，哦不对，改成四点。")
	for _, drop := range []bool{false, true} {
		interrupt.Store(drop)
		s := Start{ID: uuid.NewString(), Mode: "dictate", Style: "自然", Format: "纯文本"}
		ch := make(chan []byte, 100)
		go func() {
			defer close(ch)
			for i := 0; i < len(pcm); i += 3200 {
				ch <- pcm[i:min(i+3200, len(pcm))]
				time.Sleep(100 * time.Millisecond)
			}
		}()
		var local, raw, final string
		var recovered bool
		start := time.Now()
		cl.Record(ctx, s, ch, nil, nil, p, func(ev Event) {
			switch ev.Kind {
			case "local":
				if ev.Text != "" && local == "" {
					t.Log("first local", time.Since(start))
				}
				local = ev.Text
			case "editing":
				raw = ev.Text
			case "result":
				final = ev.Text
			case "recovering":
				recovered = true
			case "error", "empty":
				t.Error(ev.Text)
			}
		})
		t.Log("file recovery", recovered, "local", local, "ASR", raw, "LLM", final, time.Since(start))
		if e := ctx.Err(); e != nil || recovered != drop || !strings.Contains(local, "开会") || !strings.Contains(raw, "开会") || !strings.Contains(final, "开会") {
			t.Fatal("unexpected transcript", e)
		}
		cl.End(s.ID, "applied")
	}
}

func synthesize(t *testing.T, ctx context.Context, key, phrase string) []byte {
	t.Helper()
	input, _ := json.Marshal(M{"model": "qwen3-tts-flash", "input": M{"voice": "Cherry", "language_type": "Chinese", "text": phrase}})
	var original []byte
	e := asr.Events(ctx, asr.New(asr.Config{}).FileURL, key, input, func(d []byte) error {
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
	pcm := []byte{}
	for i := 0; i+5 < len(original); i += 6 {
		pcm = append(pcm, original[i:i+2]...)
		pcm = append(pcm, original[i+4:i+6]...)
	}

	return pcm
}

func TestLiveLongRecovery(t *testing.T) {
	key := os.Getenv("SAYIT_LIVE_KEY")
	if key == "" {
		t.Skip("optional long recovery test")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	first := synthesize(t, ctx, key, "第一段开始。明天下午三点开会，请把会议资料发到邮箱。")
	last := synthesize(t, ctx, key, "第二段开始。请在周五之前提交报告。测试结束。")
	pcm := make([]byte, 60*asr.Second)
	copy(pcm, first)
	copy(pcm[50*asr.Second:], last)
	raw, e := asr.New(asr.Config{Key: key}).Recover(ctx, pcm, func(s string, stable bool) {})
	t.Log("recovered", raw)
	if e != nil || !strings.Contains(raw, "会议") || !strings.Contains(raw, "报告") {
		t.Fatal(e)
	}
}

func TestLiveEdit(t *testing.T) {
	key := os.Getenv("SAYIT_LIVE_KEY")
	if key == "" {
		t.Skip("optional selection test")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	pcm := synthesize(t, ctx, key, "这个拼错了，应该写成 G I T E A，只有首字母大写。")
	raw, e := asr.New(asr.Config{Key: key}).Recover(ctx, pcm, func(string, bool) {})
	if e != nil {
		t.Fatal(e)
	}
	st := Start{Mode: "edit", Style: "自然", Selection: "Git Tea", Format: "纯文本"}
	for _, terms := range [][]Term{nil, {{Word: "Gitea", Enabled: true}}} {
		final, e := rewrite(ctx, models{Model: "qwen-plus", LLMKey: key, Base: "https://dashscope.aliyuncs.com/compatible-mode/v1"}, Settings{Language: "zh-Hans", Terms: terms}, st, raw, "", "", func(string, string) {})
		t.Log("dictionary", len(terms), "command", raw, "replacement", final)
		if e != nil || final != "Gitea" {
			t.Errorf("unexpected replacement: %q, error %v", final, e)
		}
	}
}

func TestLiveSpellings(t *testing.T) {
	key := os.Getenv("SAYIT_LIVE_KEY")
	if key == "" {
		t.Skip("optional live agent test")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	rows := make([]Record, 10)
	for i := range rows {
		rows[i] = Record{Start: Start{Selection: "明天开会"}, Raw: "改成正式语气", Text: "会议将于明天召开。"}
	}
	rows[0] = Record{Start: Start{Selection: "Git Tea"}, Raw: "这个拼错了，是 G I T E A，首字母大写", Text: "Gitea"}
	props, e := review(ctx, models{Model: "qwen-plus", LLMKey: key, Base: "https://dashscope.aliyuncs.com/compatible-mode/v1"}, rows)
	if e != nil || len(props) != 1 || props[0].Word != "Gitea" || props[0].Position != 1 {
		t.Fatal(props, e)
	}
}

func TestLiveAmbiguousSpelling(t *testing.T) {
	key := os.Getenv("SAYIT_LIVE_KEY")
	if key == "" {
		t.Skip("optional correction replay")
	}
	st := Start{Mode: "edit", Style: "自然", Selection: "Git Tea", Format: "纯文本"}
	for _, words := range [][]Term{nil, {{Word: "Gitea", Enabled: true}}} {
		final, e := rewrite(t.Context(), models{Model: "qwen-plus", LLMKey: key, Base: "https://dashscope.aliyuncs.com/compatible-mode/v1"}, Settings{Language: "zh-Hans", Terms: words}, st, "这个拼错了，应该写成JITEA，只有首字母大写。", "", "", func(string, string) {})
		t.Log("ambiguous G/J replay", len(words), final)
		if e != nil || len(words) > 0 && final != "Gitea" {
			t.Errorf("unexpected replacement %q, error %v", final, e)
		}
	}
}

func TestLiveClauseRestart(t *testing.T) {
	key := os.Getenv("SAYIT_LIVE_KEY")
	if key == "" {
		t.Skip("optional spoken correction replay")
	}
	c := models{Base: "https://dashscope.aliyuncs.com/compatible-mode/v1", Model: "qwen-plus", LLMKey: key}
	st := Start{Mode: "dictate", Format: "纯文本", Style: "自然"}
	const source = "午饭订在一楼。啊，一楼在装修，改到三楼靠窗的包间。"
	const prior = "午饭订在三楼靠窗的包间。"
	const initial = "下午2点开始讨论预算，预算暂定8000元，"
	const correction = "不对，刚才漏算了交通费，最后的预算是1万元。"
	for _, tc := range []struct{ name, accepted, clean string }{
		{"same segment", source, prior},
		{"across segments", source + initial, prior + "下午2点开始讨论预算，预算暂定8000元。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := rewrite(t.Context(), c, Settings{Language: "zh-Hans"}, st, source+initial+correction, tc.accepted, tc.clean, func(string, string) {})
			if err != nil {
				t.Fatal(err)
			}
			containsAny := func(values ...string) bool {
				for _, v := range values {
					if strings.Contains(result, v) {
						return true
					}
				}
				return false
			}
			if containsAny("预算最后的预算", "8000", "八千", "8千") || !containsAny("1万", "一万", "10000", "10,000") || !containsAny("交通费", "交通费用") || strings.Count(result, "午饭") != 1 {
				t.Fatalf("unexpected corrected transcript %q", result)
			}
		})
	}
}
