package client

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	. "github.com/Uniseem/say-it/internal/protocol"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type Client struct{ URL, Token string }

func (c Client) Call(ctx context.Context, op string, input, out any) error {
	method := "GET"
	if input != nil {
		method = "POST"
	}
	b, _ := json.Marshal(input)
	req, e := http.NewRequestWithContext(ctx, method, c.URL+"/api/"+op, bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	h := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, e := h.Do(req)
	if e != nil {
		return errors.New("无法连接服务端，请核对地址与证书")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		var x struct{ Error string }
		json.NewDecoder(r.Body).Decode(&x)
		if x.Error != "" {
			return errors.New(x.Error)
		}
		return errors.New("服务器请求失败")
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(r.Body).Decode(out)
}

func (c Client) End(id, outcome string) {
	op := "confirm"
	if outcome == "cancel" {
		op = outcome
	}
	c.Call(context.Background(), op, map[string]string{"ID": id, "Outcome": outcome}, nil)
}

// Record drains the microphone even when the upstream connection is down.
// Only this goroutine mutates the PCM buffer. WS readers transfer immutable events.
func (c Client) Record(ctx context.Context, s Start, audio <-chan []byte, options <-chan Start, retryClick <-chan struct{}, preview *Preview, emit func(Event)) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var pcm []byte
	type packet struct {
		seq int
		ev  Event
	}
	events := make(chan packet, 32)
	var seq int
	var queue chan []byte
	var halt context.CancelFunc
	start := func() {
		seq++
		attempt := seq
		var stream context.Context
		stream, halt = context.WithCancel(ctx)
		queue = make(chan []byte, 128)
		go func(st Start, q <-chan []byte) {
			publish := func(ev Event) {
				select {
				case events <- packet{attempt, ev}:
				case <-stream.Done():
				}
			}
			dial, done := context.WithTimeout(stream, 7*time.Second)
			defer done()
			ws, res, e := websocket.Dial(dial, "ws"+strings.TrimPrefix(c.URL, "http")+"/api/speech", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + c.Token}}})
			if e != nil {
				if res != nil && res.StatusCode == 401 {
					publish(Event{Kind: "error", Text: "请重新登录"})
				} else {
					publish(Event{Kind: "recover"})
				}
				return
			}
			defer ws.CloseNow()
			ws.SetReadLimit(1 << 20)
			if wsjson.Write(stream, ws, st) != nil {
				publish(Event{Kind: "recover"})
				return
			}
			go func() {
				for {
					select {
					case <-stream.Done():
						return
					case x := <-q:
						var err error
						if len(x) == 0 {
							err = wsjson.Write(stream, ws, Event{Kind: "stop"})
						} else if x[0] == 1 {
							err = ws.Write(stream, websocket.MessageText, x[1:])
						} else {
							err = ws.Write(stream, websocket.MessageBinary, x[1:])
						}
						if err != nil {
							ws.CloseNow()
							return
						}
					}
				}
			}()
			for {
				var ev Event
				if wsjson.Read(stream, ws, &ev) != nil {
					publish(Event{Kind: "recover"})
					return
				}
				publish(ev)
				if ev.Kind == "recover" || ev.Kind == "result" || ev.Kind == "error" || ev.Kind == "empty" || ev.Kind == "busy" || ev.Kind == "fileFailed" {
					return
				}
			}
		}(s, queue)
	}
	if preview != nil {
		if e := preview.Start(); e != nil {
			preview = nil
		} else {
			defer preview.CloseSession()
		}
	}
	start()
	down := false
	var retry <-chan time.Time
	var watch <-chan time.Time
	var stopped, recognized bool
	var tries int
	lost := func() {
		halt()
		down = true
		seq++
		watch = nil
		emit(Event{Kind: "offline", Text: "实时流中断，录完后自动恢复"})
		if stopped {
			retry = time.After(time.Duration(min(tries+1, 5)) * 400 * time.Millisecond)
		}
	}
	put := func(b []byte) {
		if down {
			return
		}
		select {
		case queue <- b:
		default:
			lost()
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-watch:
			lost()
		case _, open := <-retryClick:
			if !open {
				retryClick = nil
				continue
			}
			if !stopped {
				continue
			}
			if down {
				tries = 0
				retry = time.After(0)
				continue
			}
			x, _ := json.Marshal(s)
			v, _ := json.Marshal(Event{Kind: "style", Text: string(x)})
			put(append([]byte{1}, v...))
			watch = time.After(100 * time.Second)
		case opt, ok := <-options:
			if !ok {
				options = nil
				continue
			}
			s.Style = opt.Style
			s.Format = opt.Format
			x, _ := json.Marshal(opt)
			v, _ := json.Marshal(Event{Kind: "style", Text: string(x)})
			put(append([]byte{1}, v...))
		case b, ok := <-audio:
			if !ok {
				audio = nil
				stopped = true
				if preview != nil {
					local := preview.Feed(nil)
					recognized = recognized || strings.TrimSpace(local) != ""
					emit(Event{Kind: "local", Text: local})
				}
				if len(pcm) == 0 || (!recognized && !voice(pcm)) {
					emit(Event{Kind: "empty", Text: "没有检测到语音"})
					return
				}
				if down {
					retry = time.After(250 * time.Millisecond)
				} else {
					put(nil)
					watch = time.After(20 * time.Second)
				}
				continue
			}
			if len(b) == 0 {
				continue
			}
			if len(b)%2 != 0 {
				emit(Event{Kind: "error", Text: "录音数据不完整"})
				return
			}
			if len(pcm)+len(b) > 9600000 {
				emit(Event{Kind: "error", Text: "超过录音上限"})
				return
			}
			pcm = append(pcm, b...)
			put(append([]byte{0}, b...))
			if preview != nil {
				emit(Event{Kind: "local", Text: preview.Feed(b)})
			}
		case <-retry:
			retry = nil
			if tries >= 3 {
				emit(Event{Kind: "retry", Text: "网络未恢复，录音已暂存"})
				if retryClick == nil {
					return
				}
				continue
			}
			tries++
			s.File = true
			down = false
			start()
			emit(Event{Kind: "recovering", Text: "正在恢复整段录音"})
			copyOfAudio := pcm
			go func(q chan<- []byte, run context.Context) {
				for len(copyOfAudio) > 0 {
					n := min(len(copyOfAudio), 64<<10)
					select {
					case q <- append([]byte{0}, copyOfAudio[:n]...):
					case <-run.Done():
						return
					}
					copyOfAudio = copyOfAudio[n:]
				}
				select {
				case q <- nil:
				case <-run.Done():
				}
			}(queue, ctx)
			watch = time.After(100 * time.Second)
		case p := <-events:
			if p.seq != seq {
				continue
			}
			if p.ev.Kind == "asr" && strings.TrimSpace(p.ev.Text) != "" {
				recognized = true
			}
			switch p.ev.Kind {
			case "recover", "busy":
				lost()
			case "retry":
				watch = nil
				emit(p.ev)
				if retryClick == nil {
					return
				}
			case "fileFailed":
				halt()
				down = true
				seq++
				watch = nil
				emit(Event{Kind: "retry", Text: p.ev.Text})
				if retryClick == nil {
					return
				}
			case "error", "result", "empty":
				emit(p.ev)
				return
			default:
				if stopped && (s.File || p.ev.Kind == "editing" || p.ev.Kind == "preview") {
					watch = time.After(100 * time.Second)
				}
				emit(p.ev)
			}
		}
	}
}

// Remove the DC component per 20 ms block. A single click or a constant
// offset is not speech. Both decoders can independently confirm a quiet voice.
func voice(b []byte) bool {
	const window = 320
	active := 0
	for len(b) >= 2*window {
		var sum, squares int64
		for i := 0; i < window*2; i += 2 {
			x := int64(int16(binary.LittleEndian.Uint16(b[i:])))
			sum += x
			squares += x * x
		}
		if squares*window-sum*sum >= window*window*64*64 {
			active++
			if active >= 3 {
				return true
			}
		}
		b = b[2*window:]
	}
	return false
}
