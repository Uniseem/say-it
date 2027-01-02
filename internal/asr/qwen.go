// Package asr owns the audio-only Qwen streaming and file transports.
package asr

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"
	"github.com/mewkiz/flac"
	"github.com/mewkiz/flac/frame"
	"github.com/mewkiz/flac/meta"
)

const (
	Second             = 32000
	Max                = 300 * Second
	Segment            = 50 * Second
	DefaultFileModel   = "qwen-audio-4-asr"
	DefaultStreamModel = DefaultFileModel + "-streaming"
)

type M = map[string]any
type Config struct {
	StreamModel, FileModel, StreamURL, FileURL string
	Key                                        string
	Region                                     string
	Workspace                                  string
}
type Qwen struct{ Config }

func New(c Config) Qwen {
	host := "dashscope.aliyuncs.com"
	if c.Region == "ap-southeast-1" {
		host = "dashscope-intl.aliyuncs.com"
	}
	if c.Workspace != "" {
		host = c.Workspace + "." + c.Region + ".maas.aliyuncs.com"
	}
	if c.StreamURL == "" {
		c.StreamURL = "wss://" + host + "/api-ws/v1/inference"
	}
	if c.FileURL == "" {
		c.FileURL = "https://" + host + "/api/v1/services/aigc/multimodal-generation/generation"
	}
	if c.StreamModel == "" {
		c.StreamModel = DefaultStreamModel
	}
	if c.FileModel == "" {
		c.FileModel = DefaultFileModel
	}
	return Qwen{c}
}

type ProviderStatus int

func (e ProviderStatus) Error() string { return fmt.Sprintf("provider HTTP %d", int(e)) }

// ErrIncomplete prevents partial transcriptions being treated as final.
var ErrIncomplete = errors.New("incomplete recognition")
var noWords = errors.New("no speech recognized")
var ErrArrearage = errors.New("provider account overdue")

// Model Studio uses HTTP 400 for both empty audio and account arrears.
// Never include an upstream body in a client response or log.
func providerError(status int, body io.Reader) error {
	scan := bufio.NewScanner(io.LimitReader(body, 8192))
	for scan.Scan() {
		data := bytes.TrimSpace(bytes.TrimPrefix(scan.Bytes(), []byte("data:")))
		var response struct{ Code, Message string }
		if json.Unmarshal(data, &response) != nil {
			continue
		}
		switch {
		case response.Code == "Arrearage":
			return ErrArrearage
		case status == http.StatusBadRequest && response.Code == "CLIENT_ERROR" && response.Message == "ASR_RESPONSE_HAVE_NO_WORDS":
			return noWords
		}
	}
	return ProviderStatus(status)
}

var HTTP = &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func Events(ctx context.Context, url, key string, payload []byte, fn func([]byte) error) error {
	return events(ctx, url, key, payload, strings.Contains(url, "/multimodal-generation/"), fn)
}
func events(ctx context.Context, url, key string, payload []byte, audio bool, fn func([]byte) error) error {
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Accept", "text/event-stream")
	if audio {
		req.Header.Set("X-DashScope-SSE", "enable")
	}
	resp, err := HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return providerError(resp.StatusCode, resp.Body)
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			return err
		}
		return fn(data)
	}
	s := bufio.NewScanner(resp.Body)
	s.Buffer(make([]byte, 8192), 2<<20)
	for s.Scan() {
		line := s.Bytes()
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		data := bytes.TrimSpace(line[5:])
		if string(data) == "[DONE]" {
			break
		}
		if len(data) > 0 {
			if err := fn(data); err != nil {
				return err
			}
		}
	}
	return s.Err()
}

// Parts cuts near a quiet 20 ms window and preserves every sample exactly once.
func Parts(p []byte, limit int) [][]byte {
	var out [][]byte
	const win = Second / 50
	for len(p) > limit {
		cut, best := limit, int64(1<<62)
		// Avoid an unrecognizably short final request just beyond a boundary.
		reserve := min(Second, limit/4)
		last := min(limit, (len(p)-reserve)/win*win)
		for end := last; end >= win && end > limit-min(limit/2, 4*Second); end -= win {
			var e int64
			for i := end - win; i < end; i += 2 {
				v := int64(int16(binary.LittleEndian.Uint16(p[i:])))
				e += v * v
			}
			if e < best {
				best = e
				cut = end
			}
		}
		out = append(out, p[:cut])
		p = p[cut:]
	}
	if len(p) > 0 {
		out = append(out, p)
	}
	return out
}

func Encode(p []byte) ([]byte, error) {
	if len(p) == 0 || len(p)%2 != 0 || len(p) > Segment {
		return nil, errors.New("invalid PCM size")
	}
	var buf bytes.Buffer
	const block = 4096
	enc, err := flac.NewEncoder(&buf, &meta.StreamInfo{BlockSizeMin: block, BlockSizeMax: block, SampleRate: 16000, NChannels: 1, BitsPerSample: 16, NSamples: uint64(len(p) / 2)})
	if err != nil {
		return nil, err
	}
	for len(p) > 0 {
		n := min(block, len(p)/2)
		samples := make([]int32, n)
		for i := range samples {
			samples[i] = int32(int16(binary.LittleEndian.Uint16(p[2*i:])))
		}
		f := &frame.Frame{Header: frame.Header{HasFixedBlockSize: true, BlockSize: uint16(n), SampleRate: 16000, BitsPerSample: 16, Channels: frame.ChannelsMono}, Subframes: []*frame.Subframe{{SubHeader: frame.SubHeader{Pred: frame.PredVerbatim}, Samples: samples, NSamples: n}}}
		if err = enc.WriteFrame(f); err != nil {
			return nil, err
		}
		p = p[n*2:]
	}
	if err = enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type Update func(string, bool)

func (q Qwen) Recover(ctx context.Context, p []byte, update Update) (string, error) {
	if len(p) == 0 || len(p)%2 != 0 || len(p) > Max {
		return "", errors.New("invalid PCM")
	}
	var out string
	for _, part := range Parts(p, Segment) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		last, err := q.filePart(ctx, part, out, update)
		// Retry only this part, once, with shorter inputs. Discard its failed preview.
		if len(part) > 12*Second && (errors.Is(err, ErrIncomplete) || errors.Is(err, ProviderStatus(400)) || errors.Is(err, ProviderStatus(413))) {
			last = ""
			update(out, false)
			for _, sub := range Parts(part, ((len(part)+3)/4)*2) {
				if bytes.Count(sub, []byte{0}) == len(sub) {
					continue
				}
				piece, e := q.filePart(ctx, sub, out+last, update)
				if e != nil {
					return "", e
				}
				last += piece
			}
		} else if err != nil {
			return "", err
		}
		out += last
	}
	return out, nil
}
func (q Qwen) filePart(ctx context.Context, part []byte, out string, update Update) (string, error) {
	encoded, err := Encode(part)
	if err != nil {
		return "", err
	}
	uri := "data:audio/flac;base64," + base64.StdEncoding.EncodeToString(encoded)
	b, _ := json.Marshal(M{"model": q.FileModel, "input": M{"messages": []M{{"role": "user", "content": []M{{"type": "input_audio", "input_audio": M{"data": uri}}}}}}, "parameters": M{"format": "flac", "sample_rate": "16000"}})
	if len(b) > 10_000_000 {
		return "", errors.New("file too large")
	}
	var last string
	err = events(ctx, q.FileURL, q.Key, b, true, func(data []byte) error {
		var ev struct {
			Text, Code string
			Output     struct{ Text string }
		}
		if json.Unmarshal(data, &ev) != nil || ev.Code != "" {
			return errors.New("file recognition failed")
		}
		if ev.Text == "" {
			ev.Text = ev.Output.Text
		}
		if ev.Text == "" {
			return nil
		}
		if len([]rune(ev.Text)) > max(160, 25*len(part)/Second) {
			return ErrIncomplete
		}
		last = ev.Text
		update(out+last, false)
		return nil
	})
	if errors.Is(err, noWords) {
		if Voiced(part) {
			return "", ErrIncomplete
		}
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if last == "" && Voiced(part) {
		return "", ErrIncomplete
	}
	return last, nil
}
func Voiced(p []byte) bool {
	count := 0
	for i := 0; i+1 < len(p); i += 2 {
		v := int16(binary.LittleEndian.Uint16(p[i:]))
		if v > 320 || v < -320 {
			count++
			if count > 100 {
				return true
			}
		}
	}
	return false
}

type event struct {
	Header struct {
		Kind string `json:"event"`
	}
	Payload struct {
		Output struct {
			Sentence struct {
				ID        int  `json:"sentence_id"`
				End       bool `json:"sentence_end"`
				Heartbeat bool
				Text      string
			}
		}
	}
}

func (q Qwen) Stream(ctx context.Context, frames <-chan []byte, update Update) (string, error) {
	dial, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(dial, q.StreamURL, &websocket.DialOptions{HTTPClient: HTTP, HTTPHeader: http.Header{"Authorization": {"Bearer " + q.Key}}})
	if err != nil {
		return "", err
	}
	defer ws.CloseNow()
	id := uuid.NewString()
	action := func(name string, p M) M {
		return M{"header": M{"action": name, "task_id": strings.ReplaceAll(id, "-", ""), "streaming": "duplex"}, "payload": p}
	}
	err = wsjson.Write(dial, ws, action("run-task", M{"task_group": "audio", "task": "asr", "function": "recognition", "model": q.StreamModel, "parameters": M{"format": "pcm", "sample_rate": 16000}, "input": M{}}))
	if err != nil {
		return "", err
	}
	var first event
	if wsjson.Read(dial, ws, &first) != nil || first.Header.Kind != "task-started" {
		return "", errors.New("stream rejected")
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	sent := make(chan struct{})
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case b, ok := <-frames:
				if !ok {
					close(sent)
					if wsjson.Write(ctx, ws, action("finish-task", M{"input": M{}})) != nil {
						stop()
						return
					}
					select {
					case <-ctx.Done():
					case <-time.After(10 * time.Second):
						stop()
					}
					return
				}
				if ws.Write(ctx, websocket.MessageBinary, b) != nil {
					stop()
					return
				}
			}
		}
	}()
	var transcript recognition
	for {
		var e event
		if err := wsjson.Read(ctx, ws, &e); err != nil {
			return "", err
		}
		switch e.Header.Kind {
		case "task-finished":
			select {
			case <-sent:
				if transcript.pending {
					return "", ErrIncomplete
				}
				return transcript.raw, nil
			default:
				return "", errors.New("early finish")
			}
		case "task-failed":
			return "", errors.New("stream failed")
		case "result-generated":
			x := e.Payload.Output.Sentence
			if !x.Heartbeat {
				if err := transcript.apply(x.ID, x.Text, x.End, update); err != nil {
					return "", err
				}
			}
		}
	}
}

// Silent sentences consume sequence numbers but have no text to publish.
type recognition struct {
	last    int
	raw     string
	pending bool
}

func (s *recognition) apply(id int, text string, final bool, update Update) error {
	if id <= s.last || (!final && text == "") {
		return nil
	}
	if id != s.last+1 {
		return errors.New("gap in recognition")
	}
	if !final {
		s.pending = true
		update(s.raw+text, false)
		return nil
	}
	if text == "" && s.pending {
		return ErrIncomplete
	}
	s.pending = false
	s.last = id
	if text != "" {
		s.raw += text
		update(s.raw, true)
	}
	return nil
}
