package server

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/Uniseem/say-it/internal/client"
	. "github.com/Uniseem/say-it/internal/protocol"
	"net/http"
	"net/http/httptest"
	"strings"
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
	if e := c.Call(ctx, "login", init, &res); e != nil {
		t.Fatal(e)
	}
	c.Token = res.Token
	if c.Call(ctx, "login", init, nil) == nil {
		t.Fatal("initialized twice")
	}
	if e := c.Call(ctx, "models", models{Region: "cn-beijing", ASRKey: "synthetic-asr", LLMKey: "synthetic-llm", Base: "http://localhost", Model: "editor"}, nil); e != nil {
		t.Fatal(e)
	}
	var public M
	if e := c.Call(ctx, "models", nil, &public); e != nil || strings.Contains(encode(public), "synthetic") {
		t.Fatal("unexpected public config")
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
		for _, s := range []string{"[[REV", "ISE]]", "Gitea"} {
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
