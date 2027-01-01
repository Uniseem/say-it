package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/Uniseem/say-it/internal/asr"
)

func shortChecks(ctx context.Context, bins executables, enc *json.Encoder, only *regexp.Regexp) error {
	l, e := launch(ctx, bins)
	if e != nil {
		return e
	}
	defer l.close()
	s := conditionSuite{lane: l, enc: enc, only: only}
	tests := []struct{ text, want string }{
		{"行。", "行"}, {"好。", "好"}, {"不。", "不"}, {"嗯。", "嗯|恩"}, {"是。", "是"}, {"别发。", "别发"}, {"下周。", "下周"}, {"不要。", "不要"}, {"可以。", "可以"}, {"取消。", "取消"},
	}
	for i, voice := range []string{"Cherry", "Moon", "Serena", "Ethan", "Tingting", "Meijia"} {
		for k, x := range tests {
			id := fmt.Sprintf("short_%02d_%02d", i, k)
			j := job{speechCase: speechCase{Text: x.text, Require: []string{x.want}}, Voice: voice, Language: "zh-Hans", Gain: 1, Rate: 0.48}
			b, e := l.audio(j)
			if e != nil {
				return e
			}
			j.ID = id + "_source"
			s.run(j, b)
			j.ID = id + "_margin"
			p := append(make([]byte, asr.Second/4), b...)
			p = append(p, make([]byte, asr.Second/2)...)
			s.run(j, p)
			j.ID = id + "_live"
			j.Live = true
			s.run(j, b)
		}
	}
	if s.done == 0 || s.failed != 0 {
		return fmt.Errorf("flagged %d of %d observations", s.failed, s.done)
	}
	return nil
}
