package server

import (
	"context"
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
	terms, e := review(ctx, models{Base: server.URL, Model: "qwen-plus", LLMKey: "test"}, rows)
	if e != nil || len(terms) != 1 || terms[0].Word != "Gitea" {
		t.Fatal(terms, e)
	}
}
