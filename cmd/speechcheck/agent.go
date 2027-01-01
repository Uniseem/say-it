package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	. "github.com/Uniseem/say-it/internal/protocol"
)

type editFixture struct{ before, text string }

func reviewExamples() []editFixture {
	return []editFixture{
		{"明天下午三点在上海开会。", "把三点改成四点。"},
		{"请发送最新报告。", "请翻译成英文。"},
		{"北京出发。", "把北京换成南京。"},
		{"把资料给我。", "帮我把这句话说得礼貌一点。"},
		{"我已经看到了", "在结尾加上句号。"},
		{"明天午饭后在一楼大厅集合。", "集合的地点改成二楼。"},
		{"请小陈来主持。", "改成小李来主持。"},
		{"红色的文件夹", "颜色换成蓝色。"},
		{"周二提交报告。", "日期改到周五，其他不变。"},
		{"git hub", "品牌的大小写写错了，正确拼法是 GitHub，字母 G 和 H 大写。"},
		{"hello world", "全部换成大写。"},
		{"苹果，香蕉，西瓜。", "整理成列表。"},
		{"我明天上午十点到达。", "翻译成英文，保留时间。"},
		{"请在下周三之前将报告交给我。", "改成更简短的一句话。"},
		{"我同意。", "改成不同意。"},
		{"今晚吃面条。", "面条换成米饭。"},
		{"重要内容。", "给这句话加上引号。"},
		{"今天休息。", "这句话换成明天正常营业。"},
		{"周日去公园。", "把目的地换成书店。"},
		{"我把代码发到 GitHub。", "换一个平台，改成发到 Gitea。"},
		{"我们需要一周时间。", "改为两周。"},
		{"我不太确定。", "把语气改得更正式一些。"},
		{"明天有空吗。", "句号改成问号。"},
		{"今天是星期五。", "翻译成英语。"},
		{"发送给小宋。", "收件人换成老王。"},
		{"今天上午三点。", "把上午改成下午。"},
		{"第一章（草稿）", "删除括号及括号里的文字。"},
		{"这个项目由杭州团队负责。", "现在改成上海团队负责。"},
		{"明天开会。", "加上地点，在会议室开会。"},
		{"git hub 平台", "这里品牌名称拼写错误，应该是 GitHub，请注意大小写。"},
	}
}

func (l *lane) waitReview(remaining int) (Settings, error) {
	limit := time.After(70 * time.Second)
	for {
		var model struct{ Agent string }
		if err := l.cl.Call(l.ctx, "models", nil, &model); err != nil {
			return Settings{}, err
		}
		if model.Agent == fmt.Sprintf("等待编辑 · %d/10", remaining) {
			var v Settings
			err := l.cl.Call(l.ctx, "settings", nil, &v)
			return v, err
		}
		if strings.Contains(model.Agent, "未完成") {
			return Settings{}, fmt.Errorf("review failed: %s", model.Agent)
		}
		select {
		case <-l.ctx.Done():
			return Settings{}, l.ctx.Err()
		case <-limit:
			return Settings{}, fmt.Errorf("review timeout: %s", model.Agent)
		case <-time.After(200 * time.Millisecond):
		}
	}
}
func agentChecks(ctx context.Context, bins executables, enc *json.Encoder) error {
	l, e := launch(ctx, bins)
	if e != nil {
		return e
	}
	defer l.close()
	l.pinSettings = true
	v := l.config
	for i := 0; i < 200; i++ {
		v.Terms = append(v.Terms, Term{Word: fmt.Sprintf("ManualTerm%03d", i), Enabled: true})
	}
	if e = l.cl.Call(ctx, "settings", v, &l.config); e != nil {
		return e
	}
	completed := 0
	var problems []string
	for i, x := range reviewExamples() {
		j := job{speechCase: speechCase{ID: fmt.Sprintf("review_%02d", i+1), Selection: x.before, Text: x.text}, Voice: "Cherry", Language: "zh-Hans", Gain: 1, Expected: "applied", Live: i%5 == 1}
		p, e := l.audio(j)
		if e != nil {
			return e
		}
		r, e := l.run(j, p)
		if e != nil {
			return e
		}
		if r.Status != "result" {
			return fmt.Errorf("operation %d returned %s", i+1, r.Status)
		}
		if e = enc.Encode(map[string]any{"ID": j.ID, "Raw": r.Raw, "Text": r.Text, "Status": r.Status}); e != nil {
			return e
		}
		completed++
		if completed%10 != 0 && completed%10 != 9 {
			continue
		}
		cfg, e := l.waitReview(completed % 10)
		if e != nil {
			return e
		}
		learned := map[string]int{}
		for _, w := range cfg.Terms {
			if w.Origin == "agent" {
				learned[w.Word] = w.Count
			}
		}
		want := 0
		if completed >= 10 {
			want = 1
		}
		if completed == 30 {
			want = 2
		}
		if len(cfg.Terms) != 200 || learned["GitHub"] != want || len(learned) > 1 {
			problems = append(problems, fmt.Sprintf("after %d edits, expected %d corrections and observed %v", completed, want, learned))
		}
		if e = enc.Encode(map[string]any{"completed": completed, "remaining": completed % 10, "entries": len(cfg.Terms), "learned": learned, "revision": cfg.Rev}); e != nil {
			return e
		}
	}
	var history []Record
	if e = l.cl.Call(ctx, "history", nil, &history); e != nil {
		return e
	}
	if len(history) != completed {
		return fmt.Errorf("expected %d history entries, got %d", completed, len(history))
	}
	if len(problems) > 0 {
		return fmt.Errorf("unexpected learning: %s", strings.Join(problems, "; "))
	}
	return nil
}

// Exercise copy-only exclusion, a correction of two terms in one selection,
// and a disabled manual spelling surviving a review at capacity.
func evidenceChecks(ctx context.Context, bins executables, enc *json.Encoder) error {
	l, e := launch(ctx, bins)
	if e != nil {
		return e
	}
	defer l.close()
	l.pinSettings = true
	v := l.config
	v.Terms = []Term{{Word: "GitHub", Enabled: false}}
	for i := range 204 {
		v.Terms = append(v.Terms, Term{Word: fmt.Sprintf("Sample%03d", i), Enabled: true})
	}
	if e = l.cl.Call(ctx, "settings", v, &v); e != nil {
		return e
	}
	if len(v.Terms) != 200 {
		return fmt.Errorf("manual compression left %d entries", len(v.Terms))
	}
	examples := append([]editFixture{{"type script", "名字拼错了，正确拼写是 TypeScript。"}}, reviewExamples()[:9]...)
	examples = append(examples, editFixture{"github 和 javascript", "两个名字的大小写都拼错了，请纠正为 GitHub 和 JavaScript。"})
	for i, x := range examples {
		j := job{speechCase: speechCase{ID: fmt.Sprintf("evidence_%02d", i), Selection: x.before, Text: x.text}, Voice: "Cherry", Language: "zh-Hans", Gain: 1, Expected: "applied"}
		if i == 0 {
			j.Expected = "copy"
		}
		b, e := l.audio(j)
		if e != nil {
			return e
		}
		r, e := l.run(j, b)
		if e != nil {
			return e
		}
		if e = enc.Encode(map[string]any{"ID": j.ID, "Raw": r.Raw, "Text": r.Text, "Status": r.Status, "Outcome": j.Expected}); e != nil {
			return e
		}
		if r.Status != "result" {
			return fmt.Errorf("failed edit %d", i)
		}
		if i == 9 {
			settings, e := l.waitReview(9)
			if e != nil {
				return e
			}
			if settings.Rev != v.Rev {
				return fmt.Errorf("early dictionary change")
			}
		}
	}
	updated, e := l.waitReview(0)
	if e != nil {
		return e
	}
	terms := map[string]Term{}
	for _, w := range updated.Terms {
		if w.Origin == "agent" || w.Count > 0 {
			terms[w.Word] = w
		}
	}
	if e = enc.Encode(map[string]any{"entries": len(updated.Terms), "corrections": terms}); e != nil {
		return e
	}
	a, b := terms["GitHub"], terms["JavaScript"]
	if len(updated.Terms) != 200 || len(terms) != 2 || a.Count != 1 || a.Enabled || a.Origin != "manual" || b.Count != 1 || b.Origin != "agent" || !b.Enabled {
		return fmt.Errorf("invalid correction set %v", terms)
	}
	return nil
}
