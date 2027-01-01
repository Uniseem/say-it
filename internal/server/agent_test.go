package server

import (
	"context"
	"encoding/json"
	"fmt"
	. "github.com/Uniseem/say-it/internal/protocol"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestIsolatedReview(t *testing.T) {
	if _, e := exec.LookPath("codex"); e != nil {
		t.Skip("Codex CLI is optional")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var payload struct {
			Model     string
			Reasoning struct{ Effort string }
			Tools     []struct{ Name string }
		}
		json.Unmarshal(data, &payload)
		if payload.Model != "deepseek-flash" || payload.Reasoning.Effort != "none" || len(payload.Tools) != 1 || payload.Tools[0].Name != "submit_spellings" {
			t.Error("unexpected review model, reasoning or tool access")
		}
		if !strings.Contains(string(data), "Gitea") || strings.Contains(string(data), "never-transmit") {
			t.Error("wrong agent data")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, ev := range []M{
			{"type": "response.created", "response": M{"id": "resp_1"}},
			{"type": "response.output_item.done", "item": M{"type": "function_call", "name": "submit_spellings", "call_id": "call_1", "arguments": encode(M{"items": []M{{"position": 1, "word": "Gitea"}}})}},
			{"type": "response.completed", "response": M{"id": "resp_1", "status": "completed"}},
		} {
			fmt.Fprintf(w, "data: %s\n\n", encode(ev))
		}
	}))
	defer server.Close()
	rows := make([]Record, 10)
	rows[0] = Record{Start: Start{Selection: "git ya", ID: "never-transmit"}, Raw: "拼成 G I T E A", Text: "Gitea"}
	terms, e := review(ctx, models{Base: server.URL, Model: "deepseek-flash", LLMKey: "test"}, rows)
	if e != nil || len(terms) != 1 || terms[0].Word != "Gitea" {
		t.Fatal(terms, e)
	}
}

func TestBatchRejectsConcurrentChange(t *testing.T) {
	a := testAPI(t)
	for i, x := range neutralEdits() {
		if e := a.record(x.record(fmt.Sprint(i))); e != nil {
			t.Fatal(e)
		}
	}
	rows := a.batch()
	cfg := a.settings()
	cfg.Terms = []Term{{Word: "Gitea", Enabled: false}}
	if err := a.save(cfg, nil); err != nil {
		t.Fatal(err)
	}
	if e := a.finishBatch(rows, []proposal{{Position: 7, Word: "Gitea"}}, cfg.Rev); e != conflict {
		t.Fatal("stale review committed", e)
	}
	if got := a.settings().Terms[0]; got.Enabled || got.Count != 0 || len(a.batch()) != 10 {
		t.Fatal("manual update lost")
	}
}
