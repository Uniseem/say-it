package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/Uniseem/say-it/internal/client"
	. "github.com/Uniseem/say-it/internal/protocol"
)

func TestDeviceCredentialsAndHistory(t *testing.T) {
	a, e := New(t.TempDir(), http.NotFoundHandler())
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	ts := httptest.NewServer(a)
	defer ts.Close()
	ctx := t.Context()
	c := client.Client{URL: ts.URL}
	if err := a.Initialize([]byte("test-only")); err != nil {
		t.Fatal(err)
	}
	for _, desktop := range []bool{false, true} {
		var auth struct{ Token string }
		if e = c.Call(ctx, "login", M{"Password": "test-only", "Desktop": desktop}, &auth); e != nil {
			t.Fatal(e)
		}
		c.Token = auth.Token
		if e = c.Call(ctx, "device", nil, nil); (e == nil) != desktop {
			t.Fatal("wrong credential scope")
		}
	}
	cfg := a.models()
	cfg.ASRKey = "first"
	var got deviceSync
	if e = c.Call(ctx, "device", deviceSync{Models: cfg, Terms: []Term{{Word: "Gitea", Enabled: true}}}, &got); e != nil || got.Models != cfg {
		t.Fatal("initial sync failed", e)
	}
	other := cfg
	other.ASRKey = "second"
	other.Region = "ap-southeast-1"
	other.LLMKey = "local"
	other.Base = "http://localhost:9999"
	if e = c.Call(ctx, "device", deviceSync{Models: other, Terms: []Term{{Word: "Gitea"}, {Word: "GitHub"}}}, &got); e != nil || got.Models.ASRKey != "first" || got.Models.Region != cfg.Region || got.Models.Base != other.Base || got.Models.LLMKey != "local" || len(got.Terms) != 2 || !got.Terms[0].Enabled {
		t.Fatal("merge failed", e)
	}
	if e = c.Call(ctx, "speech", M{}, nil); e == nil {
		t.Fatal("unexpected audio route")
	}
	rec := neutralEdits()[0].record("edit")
	if e = c.Call(ctx, "record", rec, nil); e != nil {
		t.Fatal(e)
	}
	if len(a.batch()) != 1 {
		t.Fatal("missing edit")
	}
	rec.ID = "copy"
	rec.Outcome = "copy"
	if e = c.Call(ctx, "record", rec, nil); e != nil || len(a.batch()) != 1 {
		t.Fatal("copy entered batch", e)
	}
	rec.Duration = 300001
	if e = c.Call(ctx, "record", rec, nil); e == nil {
		t.Fatal("unbounded recording")
	}
}
func TestObjectSelectionDoesNotTrainDictionary(t *testing.T) {
	a := testAPI(t)
	a.devices["desktop"] = true
	a.tokens["desktop"] = time.Now().Add(time.Hour)
	legacy := editExample{"\uFFFC", "dictated words", "Dictated words."}.record("old")
	if err := a.record(legacy); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(a)
	defer ts.Close()
	c := client.Client{URL: ts.URL, Token: "desktop"}
	for _, outcome := range []string{"copy", "applied"} {
		rec := legacy
		rec.ID, rec.Outcome = outcome, outcome
		if err := c.Call(t.Context(), "record", rec, nil); err != nil {
			t.Fatal(err)
		}
	}
	real := editExample{"字", "改成词", "词"}.record("real")
	if err := c.Call(t.Context(), "record", real, nil); err != nil {
		t.Fatal(err)
	}
	var rows []Record
	if err := c.Call(t.Context(), "history", nil, &rows); err != nil || len(rows) != 4 {
		t.Fatalf("history count %d, error %v", len(rows), err)
	}
	for _, row := range rows {
		if row.ID == "copy" || row.ID == "applied" {
			if row.Mode != "dictate" || row.Selection != "" || row.Raw != legacy.Raw || row.Text != legacy.Text || row.Outcome != row.ID {
				t.Fatal("placeholder selection corrupted the dictation record")
			}
		}
	}
	if batch := a.batch(); len(batch) != 1 || batch[0].ID != real.ID {
		t.Fatal("only the genuine one-character edit should be eligible")
	}
}

func TestDeviceCompression(t *testing.T) {
	a, e := New(t.TempDir(), http.NotFoundHandler())
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.devices["device"] = true
	a.tokens["device"] = time.Now().Add(time.Hour)
	v := a.settings()
	for i := range 200 {
		v.Terms = append(v.Terms, Term{Word: fmt.Sprint(i), Enabled: true})
	}
	if e = a.save(v, nil); e != nil {
		t.Fatal(e)
	}
	original := a.settings()
	in := deviceSync{Models: models{ASRKey: "incoming", Region: "cn-beijing"}, Terms: []Term{{Word: "Code"}}}
	a.compress = func(ctx context.Context, c models, terms []Term) ([]Term, error) {
		return applyCompression(terms, []proposal{{1, "invented"}})
	}
	if _, e = a.syncDevice(t.Context(), "device", in); e != compressionFailed || !slices.Equal(a.settings().Terms, original.Terms) || a.models().ASRKey != "" {
		t.Fatal("invalid compression committed")
	}
	a.compress = func(ctx context.Context, c models, terms []Term) ([]Term, error) {
		x := a.settings()
		x.Preferences = "changed"
		if e := a.save(x, nil); e != nil {
			t.Fatal(e)
		}
		return applyCompression(terms, []proposal{{1, terms[0].Word}})
	}
	if _, e = a.syncDevice(t.Context(), "device", in); e != conflict || a.models().ASRKey != "" {
		t.Fatal("stale compression committed")
	}
	a.compress = func(ctx context.Context, c models, terms []Term) ([]Term, error) {
		return applyCompression(terms, []proposal{{1, terms[0].Word}})
	}
	if got, e := a.syncDevice(t.Context(), "device", in); e != nil || len(got.Terms) != 200 || got.Models.ASRKey != "incoming" || a.settings().Preferences != "changed" {
		t.Fatal("valid compression failed", e)
	}
}
