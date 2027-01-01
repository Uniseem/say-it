package main

import (
	"encoding/binary"
	"regexp"
	"strings"
	"testing"

	. "github.com/Uniseem/say-it/internal/protocol"
)

func TestDistinctScripts(t *testing.T) {
	seenIDs := map[string]bool{}
	seenText := map[string]bool{}
	patterns := map[string]bool{}
	for _, j := range volume() {
		if seenIDs[j.ID] || j.Text == "" || seenText[j.Text] || len(j.Require) == 0 {
			t.Fatal(j.ID)
		}
		seenIDs[j.ID], seenText[j.Text] = true, true
		if len(j.Parts) != 0 && strings.Join(j.Parts, " ") != j.Text {
			t.Fatalf("wrong script for %s", j.ID)
		}
		for _, p := range append([]string{j.Reject}, j.Require...) {
			if patterns[p] {
				continue
			}
			if _, e := regexp.Compile(p); e != nil {
				t.Fatal(e)
			}
			patterns[p] = true
		}
	}
	if len(seenText) < 10000 {
		t.Fatal(len(seenText))
	}
}
func TestWaveReader(t *testing.T) {
	header := append([]byte("RIFF0000WAVEfmt "), make([]byte, 20)...)
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], 1)
	binary.LittleEndian.PutUint16(header[22:], 1)
	binary.LittleEndian.PutUint32(header[24:], 16000)
	binary.LittleEndian.PutUint16(header[34:], 16)
	full := append(header, []byte("data\x02\x00\x00\x00ab")...)
	for n := range len(full) {
		if _, err := readWave(full[:n]); err == nil {
			t.Fatal(n)
		}
	}
	p, e := readWave(full)
	if e != nil || string(p) != "ab" {
		t.Fatal(e)
	}
	if distance(units("明天，见！", false), units("明天再见。", false)) != 1 || distance(units("Hello, World", true), units("Hello WORLD!", true)) != 0 {
		t.Fatal("normalization")
	}
}
func TestAudit(t *testing.T) {
	m := summarize([]report{
		{ID: "one", Hash: "a", Path: "live", DurationMS: 1000, ReplayResult: ReplayResult{Status: "result", Elapsed: 1800, FirstASR: 400}},
		{ID: "two", Hash: "a", Path: "file", ReplayResult: ReplayResult{Status: "result", FirstASR: 1}, Failure: "missing word"},
		{ID: "three", Failure: "synthesis failed"},
	})
	if m.UniqueClips != 1 || m.DuplicateClips != 1 || m.NoClip != 1 || m.Total.Results != 2 || m.Total.Passed != 1 || m.AfterStopP50 != 800 || m.FirstASRP50 != 400 {
		t.Fatal(m)
	}
	if _, e := readReports(strings.NewReader("{\"ID\":\"x\"}\n{\"ID\":\"x\"}")); e == nil {
		t.Fatal("accepted duplicate case id")
	}
}

func TestAddPreviews(t *testing.T) {
	original := []report{{ID: "a", Path: "file", Hash: "h", Failure: "missing token", ReplayResult: ReplayResult{Status: "result", Text: "text", Local: "a"}}}
	extra := []report{{ID: "a", Path: "local", Hash: "repeated"}, {ID: "b", Path: "local", Hash: "h2", ReplayResult: ReplayResult{Status: "preview", Local: "b"}}}
	rows, err := addPreviews(original, extra)
	if err != nil || len(rows) != 2 || rows[0].Hash != "h" || rows[0].Failure == "" {
		t.Fatal("overwrote cloud attempt", err)
	}
	got := summarize(rows)
	if got.Total.Results != 1 || got.Total.Passed != 0 || got.LocalPreviews != 2 || got.UniqueClips != 2 {
		t.Fatal(got)
	}
	extra[1].Text = "cloud result"
	if _, err := addPreviews(original, extra); err == nil {
		t.Fatal("accepted mixed journal")
	}
}

func TestLocalSuiteNoCredentials(t *testing.T) {
	bins := executables{local: true}
	l, err := launch(t.Context(), bins)
	if err != nil {
		t.Fatal(err)
	}
	defer l.close()
	if l.server != nil || l.cl.URL != "" || l.cl.Token != "" {
		t.Fatal("local mode opened a session")
	}
	if _, err = l.audio(job{Voice: "Cherry"}); err == nil {
		t.Fatal("allowed remote voice in local mode")
	}
	for _, j := range volume() {
		switch nativeVoice(j) {
		case "Tingting", "Meijia", "Samantha":
		default:
			t.Fatal(j.ID)
		}
	}
}

func TestPaymentErrorsStopBatch(t *testing.T) {
	if !billingError(PaymentRequired) || !billingError(AccountOverdue) || billingError("retry") {
		t.Fatal("unexpected retry policy")
	}
}
