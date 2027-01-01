//go:build darwin || windows

package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/Uniseem/say-it/internal/client"
	. "github.com/Uniseem/say-it/internal/protocol"
	"github.com/egoist/mygo/ui"
)

// Replay accepts supplied PCM instead of accessing the microphone, keyboard,
// other windows or clipboard. The caller owns its isolated server session.
func ReplayInput(ctx context.Context, in io.Reader, out io.Writer) error {
	decoder, encoder := json.NewDecoder(in), json.NewEncoder(out)
	var model *client.Preview
	var language string
	defer func() {
		if model != nil {
			model.Close()
		}
	}()
	for {
		var req Replay
		if err := decoder.Decode(&req); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		u, err := url.Parse(req.URL)
		if !req.PreviewOnly && (err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || req.Token == "") {
			return errors.New("replay requires a local session")
		}
		if err := req.Start.Validate(); err != nil {
			return err
		}
		if req.Language == "" {
			req.Language = "zh-Hans"
		}
		if req.Language != language {
			if model != nil {
				model.Close()
			}
			model, err = client.Load(modelPath(), req.Language)
			if err != nil {
				return err
			}
			language = req.Language
		}
		if err := encoder.Encode(runReplay(ctx, req, model)); err != nil {
			return err
		}
	}
}

func runReplay(parent context.Context, req Replay, model *client.Preview) (out ReplayResult) {
	start := time.Now()
	defer func() { out.Elapsed = time.Since(start).Milliseconds() }()
	if req.PreviewOnly {
		if len(req.PCM) == 0 || len(req.PCM)%2 != 0 || len(req.PCM) > 300*32000 || model.Start() != nil {
			out.Status = "error"
			return
		}
		defer model.CloseSession()
		for i := 0; i < len(req.PCM); i += 1600 {
			t := model.Feed(req.PCM[i:min(i+1600, len(req.PCM))])
			if t != "" && out.FirstLocal == 0 {
				out.FirstLocal = time.Since(start).Milliseconds()
			}
		}
		out.Local = model.Feed(nil)
		out.Status = "preview"
		return
	}
	ctx, cancel := context.WithTimeout(parent, 8*time.Minute)
	defer cancel()
	cl := client.Client{URL: req.URL, Token: req.Token}
	frames := make(chan []byte, 4)
	options := make(chan Start, 1)
	go func() {
		defer close(frames)
		switched := false
		for i := 0; i < len(req.PCM); i += 1600 {
			end := min(len(req.PCM), i+1600)
			if req.Realtime {
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Until(start.Add(time.Duration(end) * time.Second / 32000))):
				}
			}
			if req.CancelMS > 0 && end >= req.CancelMS*32 {
				cancel()
				return
			}
			if !switched && req.SwitchMS > 0 && end >= req.SwitchMS*32 {
				switched = true
				options <- Start{Style: req.NextStyle, Format: req.NextFormat}
			}
			select {
			case <-ctx.Done():
				return
			case frames <- req.PCM[i:end]:
			}
		}
	}()
	a := app{draft: ui.NewSignal(revision{}), diffInfo: str(""), stage: str(""), message: str("")}
	r := round{Start: req.Start, stopped: start}
	cl.Record(ctx, req.Start, frames, options, nil, model, func(ev Event) {
		elapsed := time.Since(start).Milliseconds()
		switch ev.Kind {
		case "local":
			if out.FirstLocal == 0 && ev.Text != "" {
				out.FirstLocal = elapsed
			}
		case "asr":
			out.Updates++
			if out.FirstASR == 0 {
				out.FirstASR = elapsed
			}
		case "segment":
			out.Segments++
		case "preview":
			out.Previews++
			if out.FirstEdit == 0 {
				out.FirstEdit = elapsed
			}
		case "recovering":
			out.Recovered = true
		case "result":
			a.showFinal(&r, ev.Text)
			out.Status = ev.Kind
			out.Text = r.full
			return
		case "retry", "error", "empty":
			out.Status = ev.Kind
			out.Error = ev.Text
			return
		}
		a.handle(&r, ev)
	})
	out.Raw = r.raw
	out.Local = r.local
	if out.Status == "" {
		if ctx.Err() == context.Canceled {
			out.Status = "cancel"
		} else {
			out.Status = "error"
			out.Error = "stream did not finish"
		}
	}
	if out.Status != "result" || strings.TrimSpace(out.Text) == "" {
		cl.End(req.Start.ID, "cancel")
	}
	return out
}
