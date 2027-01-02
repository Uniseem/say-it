package server

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/Uniseem/say-it/internal/asr"
	"github.com/Uniseem/say-it/internal/client"
	. "github.com/Uniseem/say-it/internal/protocol"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testAPI(t *testing.T) *API {
	a, e := New(t.TempDir(), http.NotFoundHandler())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(a.Close)
	return a
}
func TestBatchEligibilityAndExpiry(t *testing.T) {
	a := testAPI(t)
	put := func(id, mode, outcome string) {
		if e := a.record(Record{Start: Start{ID: id, Mode: mode, Selection: "git tea"}, Text: "Gitea and MyGo", Outcome: outcome}); e != nil {
			t.Fatal(e)
		}
	}
	put("copy", "edit", "copy")
	put("ordinary", "dictate", "applied")
	for i := 0; i < 9; i++ {
		put(fmt.Sprint(i), "edit", "applied")
	}
	if len(a.batch()) != 9 {
		t.Fatal("wrong eligibility")
	}
	put("9", "edit", "applied")
	stale := a.batch()
	if _, e := a.db.Exec("DELETE FROM history WHERE id='9'"); e != nil {
		t.Fatal(e)
	}
	if a.finishBatch(stale, []proposal{{1, "Gitea"}}, 0) != conflict {
		t.Fatal("accepted deleted evidence")
	}
	for i := 9; i < 21; i++ {
		put(fmt.Sprint(i), "edit", "applied")
	}
	first := a.batch()
	if e := a.finishBatch(first, []proposal{{1, "Gitea"}, {1, "Gitea"}, {1, "MyGo"}, {2, "absent"}, {0, "and"}}, 0); e != nil {
		t.Fatal(e)
	}
	v := a.settings()
	if len(v.Terms) != 2 || v.Terms[0].Count != 1 {
		t.Fatal(v.Terms)
	}
	if a.finishBatch(first, nil, 0) != conflict {
		t.Fatal("replayed batch")
	}
	if e := a.finishBatch(a.batch(), nil, v.Rev); e != nil {
		t.Fatal(e)
	}
	if len(a.batch()) != 1 {
		t.Fatal("unexpected backlog")
	}
	a.db.Exec("UPDATE history SET ts=?", time.Now().Add(-8*24*time.Hour).UnixMilli())
	if len(a.batch()) != 0 {
		t.Fatal("expired data")
	}
}
func TestRevisionsAndBound(t *testing.T) {
	a := testAPI(t)
	v := a.settings()
	v.Preferences = "punctuation"
	v.Language = "zh-Hans"
	for i := 0; i < 205; i++ {
		v.Terms = append(v.Terms, Term{Word: fmt.Sprint(i), Enabled: true})
	}
	if e := a.save(v, nil); e != nil {
		t.Fatal(e)
	}
	if a.save(v, nil) != conflict {
		t.Fatal("stale write")
	}
	got := a.settings()
	if len(got.Terms) != 200 || got.Rev != 1 || got.Updated <= 0 {
		t.Fatal("wrong revision or capacity")
	}
}
func TestDeploymentHint(t *testing.T) {
	a := testAPI(t)
	ts := httptest.NewServer(a)
	defer ts.Close()
	c := client.Client{URL: ts.URL}
	password := "a temporary fixture"
	if c.Call(t.Context(), "login", M{"Setup": true, "Password": password}, nil) == nil {
		t.Fatal("remote initialization accepted")
	}
	for _, bad := range []string{"short", "        ", strings.Repeat("字", 25)} {
		if a.Initialize([]byte(bad)) == nil {
			t.Fatal("invalid password accepted")
		}
	}
	if err := a.Initialize([]byte(password)); err != nil {
		t.Fatal(err)
	}
	if a.Initialize([]byte("second fixture")) == nil {
		t.Fatal("existing password replaced")
	}
	for _, tc := range []struct{ env, want string }{{"", "cli"}, {"compose", "compose"}, {"unknown", "cli"}} {
		t.Setenv("SAYIT_DEPLOYMENT", tc.env)
		var response M
		if err := c.Call(t.Context(), "login", M{"Password": password}, &response); err != nil || response["onboarding"] != tc.want {
			t.Fatal("incorrect setup method", err)
		}
	}
}

func TestSetupAndRevocation(t *testing.T) {
	a := testAPI(t)
	ts := httptest.NewServer(a)
	defer ts.Close()
	c := client.Client{URL: ts.URL}
	ctx := t.Context()
	if c.Call(ctx, "settings", nil, nil) == nil {
		t.Fatal("expected sign-in")
	}
	var res struct{ Token string }
	init := M{"Setup": true, "Password": "a synthetic passphrase"}
	if err := a.Initialize([]byte(init["Password"].(string))); err != nil {
		t.Fatal(err)
	}
	if e := c.Call(ctx, "login", M{"Password": init["Password"]}, &res); e != nil {
		t.Fatal(e)
	}
	c.Token = res.Token
	if c.Call(ctx, "login", init, nil) == nil {
		t.Fatal("initialized twice")
	}
	if e := c.Call(ctx, "models", models{StreamModel: asr.DefaultStreamModel, FileModel: asr.DefaultFileModel, Region: "cn-beijing", ASRKey: "synthetic-asr", LLMKey: "synthetic-llm", Base: "http://localhost", Model: "editor"}, nil); e != nil {
		t.Fatal(e)
	}
	var public M
	if e := c.Call(ctx, "models", nil, &public); e != nil || strings.Contains(encode(public), "synthetic") {
		t.Fatal("unexpected public config")
	}
	cfg := a.models()
	cfg.ASRKey = ""
	cfg.StreamURL = "wss://example.org/asr"
	if c.Call(ctx, "models", cfg, nil) == nil {
		t.Fatal("sent saved key to a changed target")
	}
	cfg.ASRKey = "synthetic-asr"
	cfg.StreamModel = " "
	if c.Call(ctx, "models", cfg, nil) == nil {
		t.Fatal("accepted empty stream model")
	}
	cfg.StreamModel, cfg.FileModel = "live-alias", "fallback-alias"
	cfg.FileURL = "https://example.org/file"
	cfg.Base = "https://example.org/v1/chat/completions/"
	if err := c.Call(ctx, "models", cfg, nil); err != nil {
		t.Fatal(err)
	}
	cfg.Base = "https://example.org/v1"
	if a.models() != cfg {
		t.Fatal("incomplete model configuration")
	}
	if e := c.Call(ctx, "logout", M{}, nil); e != nil {
		t.Fatal(e)
	}
	if c.Call(ctx, "settings", nil, nil) == nil {
		t.Fatal("session still active")
	}
}
func TestRewriteInputsAndRevision(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ Messages []struct{ Content string } }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		msg := payload.Messages[1].Content
		if !strings.Contains(msg, "Gitea") || strings.Contains(msg, "disabled") || strings.Contains(msg, "selected_text") != strings.Contains(msg, "spoken_instruction") {
			t.Error("unexpected prompt")
		}
		chunks := []string{"[[REV", "ISE]]", "Gitea"}
		if strings.Contains(msg, "selected_text") {
			chunks = []string{"Gitea"}
		}
		for _, s := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", encode(M{"choices": []M{{"delta": M{"content": s}, "finish_reason": "stop"}}}))
		}
	}))
	defer ts.Close()
	v := Settings{Terms: []Term{{Word: "Gitea", Enabled: true}, {Word: "disabled"}}}
	for _, mode := range []string{"dictate", "edit"} {
		st := Start{Mode: mode}
		if mode == "edit" {
			st.Selection = "Git Tea"
		}
		result, e := rewrite(context.Background(), models{Base: ts.URL}, v, st, "before after", "before", "prior", func(k, v string) {
			if strings.Contains(v, "REV") {
				t.Error("marker visible")
			}
		})
		if result != "Gitea" || e != nil {
			t.Fatal(result, e)
		}
	}
}

func TestAmbiguousContinuation(t *testing.T) {
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ Messages []struct{ Content string } }
		json.NewDecoder(r.Body).Decode(&payload)
		var fields map[string]any
		if err := json.NewDecoder(strings.NewReader(payload.Messages[1].Content)).Decode(&fields); err != nil {
			t.Error(err)
		}
		if calls.Add(1) == 1 && fields["new_speech"] != "改到杭州。" {
			t.Error("missing speech boundary")
		}
		fmt.Fprintf(w, "data: %s\n\n", encode(M{"choices": []M{{"delta": M{"content": "改在杭州开会。"}, "finish_reason": "stop"}}}))
	}))
	defer ts.Close()
	got, err := rewrite(t.Context(), models{Base: ts.URL}, Settings{}, Start{Mode: "dictate"}, "在上海开会。改到杭州。", "在上海开会。", "在上海开会。", func(k, text string) {
		if text != "改在杭州开会。" {
			t.Errorf("ambiguous draft escaped: %s", text)
		}
	})
	if calls.Load() != 2 || got != "改在杭州开会。" || err != nil {
		t.Fatal(calls.Load(), got, err)
	}
	if text, ok := joinDraft("在杭州开会。", "[[APPEND]]带上资料。", true); !ok || text != "在杭州开会。带上资料。" {
		t.Error(text)
	}
}

func TestFullDictionaryAndNonThinkingMode(t *testing.T) {
	var terms []Term
	for i := 0; i < 200; i++ {
		terms = append(terms, Term{Word: fmt.Sprintf("entry-%03d", i), Enabled: true})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string
			Thinking struct{ Type string }
			Messages []struct{ Content string }
		}
		if e := json.NewDecoder(r.Body).Decode(&body); e != nil || len(body.Messages) != 2 {
			t.Error("invalid chat request")
			return
		}
		if body.Thinking.Type != "disabled" || body.Model != "deepseek-flash" {
			t.Error("unexpected editor configuration")
		}
		var input struct {
			Dictionary []string
			Transcript string
			Selected   string `json:"selected_text"`
			New        string `json:"new_speech"`
		}
		if e := json.NewDecoder(strings.NewReader(body.Messages[1].Content)).Decode(&input); e != nil {
			t.Error(e)
			return
		}
		if len(input.Dictionary) != len(terms) {
			t.Error("partial dictionary")
			return
		}
		for i, x := range terms {
			if x.Word != input.Dictionary[i] {
				t.Error("different spelling")
				return
			}
		}
		switch {
		case input.Selected != "":
			if input.Transcript != "" {
				t.Error("unexpected dictation in an edit")
			}
		case input.Transcript == "":
			t.Error("missing transcript")
		}
		answer := "ok"
		if input.New != "" {
			answer = "[[APPEND]]ok"
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(M{"choices": []M{{"message": M{"content": answer}, "finish_reason": "stop"}}})
	}))
	defer srv.Close()
	for _, test := range []struct {
		start           Start
		previous, clean string
	}{
		{Start{Mode: "dictate"}, "", ""},
		{Start{Mode: "dictate"}, "first", "one"},
		{Start{Mode: "edit", Selection: "original"}, "", ""},
	} {
		if _, err := rewrite(t.Context(), models{Base: srv.URL, Model: "deepseek-flash"}, Settings{Terms: terms}, test.start, "first second", test.previous, test.clean, func(string, string) {}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStudioFlash(t *testing.T) {
	c := models{Base: "https://dashscope.aliyuncs.com/compatible-mode/v1", Model: "deepseek-v4.1-flash-1214"}
	body := editorRequest(c, "instruction", "data")
	if body["enable_thinking"] != false || body["thinking"] != nil || body["model"] != c.Model {
		t.Fatal("invalid Model Studio parameters")
	}
	for _, status := range []asr.ProviderStatus{402, 429, 503} {
		if msg := publicError(fmt.Errorf("model: %w", status)); !strings.Contains(msg, fmt.Sprint(int(status))) {
			t.Error(status, msg)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"delta":{"reasoning_content":"unexpected","content":"draft"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	c.Base = srv.URL
	if err := chat(t.Context(), c, "instruction", "data", func(string) { t.Error("published reasoning response") }); err == nil {
		t.Error("accepted reasoning")
	}
}

func TestCrossSegmentRecalculation(t *testing.T) {
	const first = "下午两点讨论预算，原定八千元。"
	const second = "等一下，漏算了交通费，最终预算改为一万元。"
	const corrected = "下午两点讨论预算，之前漏算了交通费，预算改为一万元。"
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct{ Messages []struct{ Content string } }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 2 {
			t.Error("missing editor request")
			return
		}
		var fields M
		if err := json.NewDecoder(strings.NewReader(body.Messages[1].Content)).Decode(&fields); err != nil {
			t.Error(err)
			return
		}
		if fields["transcript"] != first+second || fields["new_speech"] != second || fields["accepted_output"] != nil || strings.Contains(body.Messages[0].Content, "[[APPEND]]") {
			t.Error("expected a fresh draft with the speech boundary")
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(M{"choices": []M{{"message": M{"content": corrected}, "finish_reason": "stop"}}})
	}))
	defer srv.Close()
	got, err := rewrite(t.Context(), models{Base: srv.URL}, Settings{}, Start{Mode: "dictate"}, first+second, first, first, func(_ string, text string) {
		if text != corrected {
			t.Error("stale value in preview", text)
		}
	})
	if err != nil || got != corrected || calls.Load() != 1 {
		t.Fatal(got, err, calls.Load())
	}
}

func TestNumericCorrectionBoundary(t *testing.T) {
	for _, tc := range []struct {
		source, suffix string
		want           bool
	}{
		{"预算8000元。刚才漏算了交通费。", "最终是1万元。", true},
		{"Book six seats.", "Actually, make that eight.", true},
		{"上个月预算八千元。", "这个月预算一万元。", false},
		{"先订六桌。改成八桌。", "下午三点到。", false},
		{"在上海开会。", "改到杭州。", false},
	} {
		if needsFullRevision(tc.source, tc.suffix) != tc.want {
			t.Error(tc.source, tc.suffix)
		}
	}
}
