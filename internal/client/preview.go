package client

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"github.com/ebitengine/purego"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Preview is owned by one worker. A session must finish before reusing its model.
type Preview struct {
	model, session           uintptr
	load                     func(*byte, uintptr, *byte, uintptr, *byte, uintptr) uintptr
	newSession               func(uintptr, string, uintptr, uint32, int32, *byte, uintptr) uintptr
	push                     func(uintptr, *float32, uintptr) string
	finish                   func(uintptr) string
	closeSession, free       func(uintptr)
	lang, committed, partial string
}

var libraries sync.Map

// Keep one process-wide handle per library. PureGo bindings need a live handle.
func library(path string) (uintptr, error) {
	load, _ := libraries.LoadOrStore(path, sync.OnceValues(func() (uintptr, error) { return openLib(path) }))
	return load.(func() (uintptr, error))()
}
func Load(dir, lang string) (*Preview, error) {
	lib := map[string]string{"darwin": "libtinyasr.dylib", "windows": "tinyasr.dll", "linux": "libtinyasr.so"}[runtime.GOOS]
	h, e := library(filepath.Join(dir, lib))
	if e != nil {
		return nil, e
	}
	p := &Preview{lang: lang}
	purego.RegisterLibFunc(&p.load, h, "tinyasr_load")
	purego.RegisterLibFunc(&p.newSession, h, "tinyasr_session_new")
	purego.RegisterLibFunc(&p.push, h, "tinyasr_session_push")
	purego.RegisterLibFunc(&p.finish, h, "tinyasr_session_finish")
	purego.RegisterLibFunc(&p.closeSession, h, "tinyasr_session_free")
	purego.RegisterLibFunc(&p.free, h, "tinyasr_free")
	name := "zh.tzf"
	if !strings.HasPrefix(lang, "zh") {
		name = "en-ru-uk.tzf"
	}
	data, e := os.ReadFile(filepath.Join(dir, name))
	if e != nil {
		return nil, e
	}
	vad, e := os.ReadFile(filepath.Join(dir, "silero_vad.onnx"))
	if e != nil {
		return nil, e
	}
	if len(data) == 0 || len(vad) == 0 {
		return nil, errors.New("missing local model")
	}
	errBuf := make([]byte, 512)
	p.model = p.load(&data[0], uintptr(len(data)), &vad[0], uintptr(len(vad)), &errBuf[0], 512)
	if p.model == 0 {
		return nil, errors.New(strings.TrimRight(string(errBuf), "\x00"))
	}
	return p, nil
}
func (p *Preview) Start() error {
	p.CloseSession()
	var b [512]byte
	p.session = p.newSession(p.model, p.lang, 0, 4, 0, &b[0], 512)
	if p.session == 0 {
		return errors.New(strings.TrimRight(string(b[:]), "\x00"))
	}
	p.partial = ""
	p.committed = ""
	return nil
}
func (p *Preview) CloseSession() {
	if p.session != 0 {
		p.closeSession(p.session)
		p.session = 0
	}
}
func (p *Preview) Close() {
	p.CloseSession()
	if p.model != 0 {
		p.free(p.model)
		p.model = 0
	}
}

type word struct {
	Text string
	Join bool
}

func join(s string, words []word) string {
	for _, w := range words {
		if !w.Join && s != "" && !strings.HasSuffix(s, "\n") {
			s += " "
		}
		s += w.Text
	}
	return s
}
func (p *Preview) Feed(pcm []byte) string {
	var j string
	if len(pcm) < 2 {
		j = p.finish(p.session)
	} else {
		samples := make([]float32, len(pcm)/2)
		for i := range samples {
			samples[i] = float32(int16(binary.LittleEndian.Uint16(pcm[2*i:]))) / 32768
		}
		j = p.push(p.session, &samples[0], uintptr(len(samples)))
	}
	var evs []struct {
		Type              string
		Words, Open, Tail []word
	}
	json.Unmarshal([]byte(j), &evs)
	for _, ev := range evs {
		switch ev.Type {
		case "commit":
			p.committed = join(p.committed, ev.Words)
			p.partial = ""
		case "replace":
			p.committed = join("", ev.Words)
			p.partial = ""
		case "partial":
			p.partial = strings.TrimPrefix(join(join(p.committed, ev.Open), ev.Tail), p.committed)
		}
	}
	return p.committed + p.partial
}
