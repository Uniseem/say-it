package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/Uniseem/say-it/internal/asr"
	"github.com/Uniseem/say-it/internal/client"
	. "github.com/Uniseem/say-it/internal/protocol"
	"github.com/google/uuid"
)

const studioEditor = "deepseek-v4.1-flash-1214"

type executables struct {
	server, desktop, voice string
	bailian, local         bool
}
type pipe struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	enc    *json.Encoder
	dec    *json.Decoder
	reader *bufio.Reader
}

func process(ctx context.Context, path string, args ...string) (*pipe, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "SAYIT_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	in, e := cmd.StdinPipe()
	if e != nil {
		return nil, e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	cmd.Stderr = os.Stderr
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	return &pipe{cmd, in, json.NewEncoder(in), json.NewDecoder(out), bufio.NewReader(out)}, nil
}
func (p *pipe) stop() {
	if p == nil {
		return
	}
	p.in.Close()
	p.cmd.Process.Kill()
	p.cmd.Wait()
}

type lane struct {
	pinSettings    bool
	cl             client.Client
	config         Settings
	root           string
	server         *exec.Cmd
	desktop, voice *pipe
	bins           executables
	ctx            context.Context
}

func (l *lane) close() {
	l.voice.stop()
	l.desktop.stop()
	if l.server != nil && l.server.Process != nil {
		l.server.Process.Signal(os.Interrupt)
		timer := time.AfterFunc(5*time.Second, func() { l.server.Process.Kill() })
		l.server.Wait()
		timer.Stop()
	}
	if l.root != "" {
		os.RemoveAll(l.root)
	}
}
func launch(ctx context.Context, bins executables) (*lane, error) {
	if bins.local {
		return &lane{ctx: ctx, bins: bins, pinSettings: true}, nil
	}
	root, e := os.MkdirTemp("", "sayit-isolated-")
	if e != nil {
		return nil, e
	}
	l := &lane{ctx: ctx, bins: bins, root: root}
	ready := false
	defer func() {
		if !ready {
			l.close()
		}
	}()
	pwd := make([]byte, 24)
	rand.Read(pwd)
	srv := exec.CommandContext(ctx, bins.server, "-password", base64.RawURLEncoding.EncodeToString(pwd), "-listen", "127.0.0.1:0", "-data", root)
	l.server = srv
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "SAYIT_") {
			srv.Env = append(srv.Env, item)
		}
	}
	r, e := srv.StderrPipe()
	if e != nil {
		return nil, e
	}
	if e = srv.Start(); e != nil {
		return nil, e
	}
	reader := bufio.NewReader(r)
	line, e := reader.ReadString('\n')
	if e != nil {
		return nil, errors.New("server startup failed")
	}
	address := regexp.MustCompile(`127\.0\.0\.1:[0-9]+`).FindString(line)
	if address == "" {
		return nil, errors.New("missing loopback address")
	}
	go io.Copy(io.Discard, reader)
	l.cl.URL = "http://" + address
	var login struct{ Token string }
	if e = l.cl.Call(ctx, "login", map[string]any{"Password": base64.RawURLEncoding.EncodeToString(pwd), "Desktop": true}, &login); e != nil {
		return nil, e
	}
	l.cl.Token = login.Token
	base, model, key := "https://api.deepseek.com", "deepseek-flash", os.Getenv("SAYIT_DEEPSEEK_KEY")
	if bins.bailian {
		base, model, key = "https://dashscope.aliyuncs.com/compatible-mode/v1", studioEditor, os.Getenv("SAYIT_LIVE_KEY")
	}
	if e = l.cl.Call(ctx, "models", map[string]string{"ASRKey": os.Getenv("SAYIT_LIVE_KEY"), "Region": "cn-beijing", "LLMKey": key, "Base": base, "Model": model}, nil); e != nil {
		return nil, e
	}
	if e = l.cl.Call(ctx, "settings", nil, &l.config); e != nil {
		return nil, e
	}
	l.desktop, e = process(ctx, bins.desktop, "--replay-stdin")
	if e != nil {
		return nil, e
	}
	ready = true
	return l, nil
}
func (l *lane) configure(j job) error {
	word := ""
	if len(l.config.Terms) > 0 {
		word = l.config.Terms[0].Word
	}
	if l.config.Language == j.Language && word == j.Word {
		return nil
	}
	v := l.config
	v.Language = j.Language
	v.Terms = []Term{}
	if j.Word != "" {
		v.Terms = []Term{{Word: j.Word, Enabled: true}}
	}
	return l.cl.Call(l.ctx, "settings", v, &l.config)
}
func (l *lane) run(j job, pcm []byte) (ReplayResult, error) {
	var answer ReplayResult
	if !l.pinSettings {
		if err := l.configure(j); err != nil {
			return answer, err
		}
	}
	st := Start{ID: uuid.NewString(), Mode: "dictate", Style: j.Style, Format: j.Format, Selection: j.Selection, File: !j.Live}
	if st.Selection != "" {
		st.Mode = "edit"
	}
	if st.Format == "" {
		st.Format = "纯文本"
	}
	if st.Style == "" {
		st.Style = "正式"
		if j.SwitchMS > 0 {
			st.Style = "自然"
		}
	}
	req := Replay{PreviewOnly: l.bins.local, URL: l.cl.URL, Token: l.cl.Token, Start: st, Language: j.Language, PCM: pcm, Realtime: j.Live, DropMS: j.DropMS, CancelMS: j.CancelMS, SwitchMS: j.SwitchMS, NextStyle: "正式", NextFormat: "Markdown"}
	if l.desktop == nil {
		p, e := process(l.ctx, l.bins.desktop, "--replay-stdin")
		if e != nil {
			return answer, e
		}
		l.desktop = p
	}
	if err := l.desktop.enc.Encode(req); err != nil {
		l.desktop.stop()
		l.desktop = nil
		return answer, err
	}
	if err := l.desktop.dec.Decode(&answer); err != nil {
		l.desktop.stop()
		l.desktop = nil
		return answer, err
	}
	if billingError(answer.Error) {
		return answer, errors.New("provider account unavailable")
	}
	if !l.bins.local && answer.Status == "result" {
		outcome := "copy"
		if j.Expected == "applied" {
			outcome = "applied"
		}
		if j.SwitchMS > 0 && j.SwitchMS <= len(pcm)/32 {
			st.Style, st.Format = req.NextStyle, req.NextFormat
		}
		if err := l.cl.Call(l.ctx, "record", Record{Start: st, Raw: answer.Raw, Text: answer.Text, Duration: int64(len(pcm) / 32), Rev: l.config.Rev, Outcome: outcome}, nil); err != nil {
			return answer, err
		}
	}
	return answer, nil
}

func (l *lane) native(j job, text string) ([]byte, error) {
	if l.voice == nil {
		p, e := process(l.ctx, l.bins.voice)
		if e != nil {
			return nil, e
		}
		l.voice = p
	}
	if e := l.voice.enc.Encode(map[string]any{"text": text, "voice": j.Voice, "rate": j.Rate}); e != nil {
		l.voice.stop()
		l.voice = nil
		return nil, e
	}
	line, e := l.voice.reader.ReadString('\n')
	if e != nil {
		l.voice.stop()
		l.voice = nil
		return nil, e
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(line))
}

var speechClock <-chan time.Time

func (l *lane) audio(j job) ([]byte, error) {
	if l.bins.local && j.Voice != "Tingting" && j.Voice != "Meijia" && j.Voice != "Samantha" {
		return nil, errors.New("local suite requires a native voice")
	}
	parts := j.Parts
	if len(parts) == 0 {
		parts = []string{j.Text}
	}
	p := make([]byte, j.Lead*32)
	for i, text := range parts {
		if i > 0 {
			p = append(p, make([]byte, j.Gap*32)...)
		}
		var clip []byte
		var err error
		for attempt := 0; attempt < 3; attempt++ {
			if attempt > 0 {
				select {
				case <-l.ctx.Done():
					return nil, l.ctx.Err()
				case <-time.After(time.Second * time.Duration(2<<attempt)):
				}
			}
			switch j.Voice {
			case "Tingting", "Meijia", "Samantha":
				clip, err = l.native(j, text)
			default:
				select {
				case <-l.ctx.Done():
					return nil, l.ctx.Err()
				case <-speechClock:
				}
				lang := "Chinese"
				if j.english() {
					lang = "English"
				}
				ctx, cancel := context.WithTimeout(l.ctx, 25*time.Second)
				clip, err = renderSpeech(ctx, os.Getenv("SAYIT_LIVE_KEY"), j.Voice, lang, text)
				cancel()
			}
			if errors.Is(err, asr.ErrArrearage) || errors.Is(err, asr.ProviderStatus(402)) {
				return nil, err
			}
			if err == nil && len(clip) > 0 {
				break
			}
		}
		if err != nil {
			return nil, err
		}
		if len(clip) < 640 {
			return nil, errors.New("no audio")
		}
		p = append(p, clip...)
	}
	p = append(p, make([]byte, j.Tail*32)...)
	if j.Gain != 1 || j.Noise > 0 {
		var seed uint32 = 19
		for i := 0; i < len(p); i += 2 {
			seed = 1664525*seed + 1013904223
			sample := float64(int16(binary.LittleEndian.Uint16(p[i:])))*j.Gain + j.Noise*float64(int16(seed>>16))
			binary.LittleEndian.PutUint16(p[i:], uint16(int16(math.Max(-32768, math.Min(32767, sample)))))
		}
	}
	return p, nil
}
func renderSpeech(ctx context.Context, key, voice, lang, text string) ([]byte, error) {
	input, _ := json.Marshal(asr.M{"model": "qwen3-tts-flash", "input": asr.M{"voice": voice, "language_type": lang, "text": text}})
	var samples []byte
	err := asr.Events(ctx, asr.New(asr.Config{}).FileURL, key, input, func(d []byte) error {
		var v struct {
			Output struct{ Audio struct{ Data string } }
		}
		if e := json.Unmarshal(d, &v); e != nil {
			return e
		}
		b, e := base64.StdEncoding.DecodeString(v.Output.Audio.Data)
		samples = append(samples, b...)
		return e
	})
	if err != nil {
		return nil, err
	}
	if len(samples) < 2400 {
		return nil, errors.New("missing synthesized audio")
	}
	pcm := make([]byte, 0, len(samples)*2/3)
	for i := 0; i+5 < len(samples); i += 6 {
		pcm = append(pcm, samples[i], samples[i+1], samples[i+4], samples[i+5])
	}
	return pcm, nil
}
