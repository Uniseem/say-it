package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Uniseem/say-it/internal/asr"
	. "github.com/Uniseem/say-it/internal/protocol"
)

// Intercept only the first upgraded connection to this disposable instance.
// The same desktop process must recover the complete clip via its next dial.
func breakFirstStream(l *lane, after time.Duration) (func(), error) {
	target, _ := url.Parse(l.cl.URL)
	proxy := httputil.NewSingleHostReverseProxy(target)
	local, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		return nil, e
	}
	var first sync.Once
	type key struct{}
	server := &http.Server{ConnContext: func(ctx context.Context, conn net.Conn) context.Context { return context.WithValue(ctx, key{}, conn) }, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/speech" {
			first.Do(func() {
				conn := r.Context().Value(key{}).(net.Conn)
				time.AfterFunc(after, func() { conn.Close() })
			})
		}
		proxy.ServeHTTP(w, r)
	})}
	go server.Serve(local)
	l.cl.URL = "http://" + local.Addr().String()
	return func() { l.cl.URL = target.String(); server.Close() }, nil
}

type conditionSuite struct {
	lane           *lane
	enc            *json.Encoder
	only           *regexp.Regexp
	failed, done   int
	requireSegment bool
}

func (s *conditionSuite) run(j job, pcm []byte) {
	if !s.only.MatchString(j.ID) {
		return
	}
	j.Language = "zh-Hans"
	s.done++
	result := report{ID: j.ID, Path: "file", DurationMS: len(pcm) / 32, Hash: fmt.Sprintf("%x", sha256.Sum256(pcm)), Voice: "mixed"}
	if j.Live {
		result.Path = "live"
	}
	answer, e := s.lane.run(j, pcm)
	result.ReplayResult = answer
	want := j.Expected
	if want == "" {
		want = "result"
	}
	switch {
	case e != nil:
		result.Failure = e.Error()
	case answer.Status != want:
		result.Failure = "expected " + want + " got " + answer.Status
	case want != "result" && answer.Text != "":
		result.Failure = "unexpected output"
	case strings.HasPrefix(j.ID, "drop_") && !answer.Recovered:
		result.Failure = "no recovery"
	case !strings.HasPrefix(j.ID, "drop_") && answer.Recovered:
		result.Failure = "unexpected fallback"
	case s.requireSegment && answer.Segments == 0:
		result.Failure = "no intermediate segment"
	case want == "result":
		result.Failure = j.check(answer.Text)
	}
	if j.SwitchMS != 0 {
		var h []Record
		if e := s.lane.cl.Call(s.lane.ctx, "history", nil, &h); e != nil || len(h) == 0 || h[0].Style != "正式" || h[0].Format != "Markdown" {
			result.Failure = "style switch lost"
		}
	}
	if result.Failure != "" {
		s.failed++
	}
	if e := s.enc.Encode(result); e != nil {
		panic(e)
	}
}

func (l *lane) clips(lines []string) ([][]byte, error) {
	clips := make([][]byte, len(lines))
	for i, text := range lines {
		b, e := l.audio(job{speechCase: speechCase{Text: text}, Voice: []string{"Cherry", "Ethan"}[i%2], Gain: 1})
		if e != nil {
			return nil, e
		}
		clips[i] = clipSpeech(b)
	}
	return clips, nil
}

func runConditions(ctx context.Context, bins executables, enc *json.Encoder, only *regexp.Regexp, maximum bool) error {
	l, e := launch(ctx, bins)
	if e != nil {
		return e
	}
	defer l.close()
	c := conditionSuite{lane: l, enc: enc, only: only}
	if maximum {
		e = c.maximum()
	} else {
		e = c.boundaries()
	}
	if e != nil {
		return e
	}
	if c.done == 0 || c.failed != 0 {
		return fmt.Errorf("flagged %d of %d cases", c.failed, c.done)
	}
	return nil
}
func clipSpeech(p []byte) []byte {
	loud := func(i int) bool { return math.Abs(float64(int16(binary.LittleEndian.Uint16(p[i:])))) > 260 }
	start, end := 0, len(p)
	for start < end && !loud(start) {
		start += 2
	}
	for end > start && !loud(end-2) {
		end -= 2
	}
	return p[max(0, start-160):min(len(p), end+160)]
}

func (c *conditionSuite) maximum() error {
	lines := []string{
		"今天的旅行从杭州出发，大家先去西湖边走一圈，早上八点半在湖边的咖啡馆集合。请把随身的雨伞带好。",
		"上午十点，我们一起去植物园看花，记得准备好相机。",
		"接下来是午饭安排。中午在南京路旁边的餐厅吃饭，想吃清淡一点的同事可以点一份蔬菜沙拉。",
		"午饭后请大家在书店门口等我，拿到明信片再出发。",
		"第三站是博物馆。我们有两个小时可以自由参观，请务必在下午三点之前把语音导览设备还给服务台。",
		"如果有时间，就去楼上的展厅看一看新到的油画。",
		"傍晚我们去码头坐船，沿着河边慢慢欣赏风景。上船的时候记得检查船票，不要把背包落在岸上。",
		"到达对岸以后，请大家从东门出去，我们去附近的公园散步。",
		"晚上先去剧院看一场演出，大家记得提前十分钟入场，找到自己的座位后把手机调到静音模式。",
		"演出结束以后，我会带大家去吃夜宵，想早点休息也可以先回酒店。",
		"最后说一下第二天的安排。早餐从七点开始，餐厅就在大堂旁边。退房前请检查自己的房间。",
		"明天我们坐高铁回家。这次旅程到这里结束，祝大家一路平安。",
	}

	clips, e := c.lane.clips(lines)
	if e != nil {
		return e
	}
	pcm := make([]byte, asr.Max)
	for i, b := range clips {
		if len(b) > 20*asr.Second {
			return fmt.Errorf("fixture exceeds slot")
		}
		start := i / 2 * asr.Segment
		if i%2 == 1 {
			start += asr.Segment - len(b) - asr.Second/2
		}
		copy(pcm[start:], b)
	}

	for _, live := range []bool{true, false} {
		j := job{speechCase: speechCase{ID: fmt.Sprintf("maximum_%v", live), Require: []string{"西湖", "植物园", "沙拉", "明信片", "博物馆", "油画", "码头", "公园", "剧院", "酒店", "早餐", "高铁", "平安"}}, Live: live}
		c.run(j, pcm)
	}
	c.run(job{speechCase: speechCase{ID: "over_limit"}, Expected: "error"}, append(pcm, 0, 0))
	return nil
}
func stitch(clips [][]byte, gap int) []byte {
	var p []byte
	for i, b := range clips {
		if i > 0 {
			p = append(p, make([]byte, gap*32)...)
		}
		p = append(p, b...)
	}
	return p
}
func (c *conditionSuite) boundaries() error {
	lines := []string{
		"下周三早上九点在上海开会，大家先准备好资料。",
		"不对，改到下周四上午十点，地点也改成杭州。",
		"总共十二个人，哦，刚才漏算了两位设计师，一共十四个人。",
		"我们先用二十分钟做产品演示，然后留十分钟提问。",
		"下午两点讨论预算，原定八千元。",
		"等一下，漏算了交通费，最终预算改为一万元。",
		"请小李整理会议纪要，明天中午之前发到群里。",
		"最后提醒一下，别忘了带上电脑和充电器。",
	}

	clips, e := c.lane.clips(lines)
	if e != nil {
		return e
	}
	for _, live := range []bool{false, true} {
		run := func(id string, p []byte, want []string, reject string) {
			if live {
				id = "live_" + id
			}
			c.run(job{speechCase: speechCase{ID: id, Require: want, Reject: reject}, Live: live}, p)
		}
		want := []string{"周四|星期四|周4", "杭州", "14|十四", "演示", "1万|一万|10,?000", "交通", "设计师", "纪要", "充电"}
		reject := "预算最后的预算|上海|八千|8千|8,?000|十二个|12个|充电器.*充电器"
		for _, gap := range []int{0, 120, 650, 1500, 5000} {
			run(fmt.Sprintf("gap_%dms", gap), stitch(clips, gap), want, reject)
		}
		for _, padding := range [][2]int{{0, 0}, {1, 0}, {0, 4}, {4, 4}, {15, 0}, {0, 15}} {
			p := append(make([]byte, padding[0]*asr.Second), clips[7]...)
			p = append(p, make([]byte, padding[1]*asr.Second)...)
			run(fmt.Sprintf("padding_%d_%d", padding[0], padding[1]), p, []string{"电脑", "充电"}, "")
		}
		if !live {
			for _, ms := range []int{49990, 50000, 50010, 50200, 50500, 51400, 99990, 100010} {
				p := make([]byte, ms*32)
				copy(p, clips[0])
				copy(p[len(p)-len(clips[7]):], clips[7])
				run(fmt.Sprintf("boundary_%dms", ms), p, []string{"资料", "充电"}, "")
			}
		}
		for _, scale := range []float64{0.01, 0.03, 0.1, 0.5, 1.8} {
			p := make([]byte, len(clips[3]))
			for i := 0; i < len(p); i += 2 {
				x := float64(int16(binary.LittleEndian.Uint16(clips[3][i:]))) * scale
				binary.LittleEndian.PutUint16(p[i:], uint16(int16(min(32767, max(-32768, x)))))
			}
			run(fmt.Sprintf("gain_%.2f", scale), p, []string{"演示", "提问"}, "")
		}
		if !live {
			for i := 0; i < 4; i++ {
				clip := clips[2*i]
				n := (asr.Segment - len(clip)/2) &^ 1
				p := append(make([]byte, n), clip...)
				run(fmt.Sprintf("mid_word_%d", i), p, strings.Split([]string{"上海,资料", "设计师", "预算", "纪要"}[i], ","), "")
			}
		}
	}

	silent := make([]byte, asr.Second*2)
	for _, id := range []string{"silence", "offset", "click", "low_noise", "no_frames"} {
		p := append([]byte{}, silent...)
		switch id {
		case "offset":
			for k := 1; k < len(p); k += 2 {
				p[k] = 3
			}
		case "click":
			p[511] = 110
		case "low_noise":
			for k := 0; k < len(p); k += 2 {
				binary.LittleEndian.PutUint16(p[k:], uint16(int16(k%31-15)))
			}
		case "no_frames":
			p = nil
		}
		c.run(job{speechCase: speechCase{ID: id}, Expected: "empty"}, p)
	}
	c.run(job{speechCase: speechCase{ID: "odd_byte"}, Expected: "error"}, []byte{42})
	c.run(job{speechCase: speechCase{ID: "cancel_voice"}, Expected: "cancel", Live: true, CancelMS: 1250}, clips[0])
	c.run(job{speechCase: speechCase{ID: "switch_voice", Require: []string{"电脑", "充电"}}, Live: true, SwitchMS: 800}, clips[7])
	for i, delay := range []time.Duration{450 * time.Millisecond, 2500 * time.Millisecond} {
		id := fmt.Sprintf("drop_%d", i)
		if !c.only.MatchString(id) {
			continue
		}
		stop, e := breakFirstStream(c.lane, delay)
		if e != nil {
			return e
		}
		c.run(job{speechCase: speechCase{ID: id, Require: []string{"资料", "电脑", "充电"}}, Live: true}, stitch([][]byte{clips[0], clips[7]}, 750))
		stop()
	}
	return nil
}
