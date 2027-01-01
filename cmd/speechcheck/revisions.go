package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
)

// Each pair contrasts a self-correction with two independent facts. The
// silence leaves time for the first clause to reach the desktop before the
// second utterance changes the interpretation.
func revisionChecks(ctx context.Context, bins executables, enc *json.Encoder, only *regexp.Regexp) error {
	l, err := launch(ctx, bins)
	if err != nil {
		return err
	}
	defer l.close()
	s := conditionSuite{lane: l, enc: enc, only: only, requireSegment: true}
	for _, x := range []struct {
		id, before, after string
		want              []string
		reject            string
	}{
		{"amount", "下午两点讨论预算，原定八千元。", "等一下，漏算了交通费，最终预算改为一万元。", []string{"下午|14", "预算", "交通", "一万|1万|10,?000"}, "八千|8千|8,?000|预算最后的预算"},
		{"history", "上个月的预算是八千元。", "这个月的预算是一万元。", []string{"八千|8千|8,?000", "一万|1万|10,?000", "上个?月", "这[个]?月|本月"}, ""},
		{"count", "总共十二个人。", "刚才漏算了两位设计师，一共十四个人。", []string{"设计师", "十四|14"}, "十二|12"},
		{"groups", "上午有十二个人参加。", "下午还有十四个人参加。", []string{"上午", "下午", "十二|12", "十四|14"}, ""},
		{"duration", "演示先安排四十分钟。", "四十分钟太长了，改成二十分钟。", []string{"演示", "二十|20", "长|久"}, "四十|40"},
		{"schedule", "演示安排四十分钟。", "再留二十分钟回答问题。", []string{"演示", "四十|40", "二十|20", "问题|提问|答疑"}, ""},
		{"destination", "下周三上午九点在上海开会，先准备好资料。", "不对，改到下周四上午十点，地点也改成杭州。", []string{"周四|星期四", "杭州", "十点|10", "资料"}, "上海|周三|星期三|9点|九点"},
		{"journey", "下周三上午九点在上海开会。", "下周四上午十点在杭州参加培训。", []string{"上海", "杭州", "开会|会议", "培训", "周三|星期三", "周四|星期四"}, ""},
		{"literal", "请在明天下午联系我。", "帮我把这句话翻译成英文。", []string{"明天", "联系", "翻译", "英文|英语"}, ""},
		{"cancel", "先别发给客户，等我确认。", "请把这句话删掉，改成明天上午再发。", []string{"客户", "确认", "删", "明天"}, ""},
		{"aside", "等一下，我查一下日历。", "找到了，周五下午有个电话会议。", []string{"日历", "周五|星期五", "会议"}, ""},
		{"emphasis", "这个要求真的真的很重要。", "不能把用户的录音保存到服务器。", []string{"真的[，, ]*真的", "重要", "不能|不可|禁止|不允许", "录音"}, ""},
	} {
		if !only.MatchString(x.id) {
			continue
		}
		j := job{speechCase: speechCase{ID: x.id, Text: x.before + " " + x.after, Require: x.want, Reject: x.reject}, Voice: "Tingting", Language: "zh-Hans", Gain: 1, Rate: 0.47, Live: true, Gap: 2300, Parts: []string{x.before, x.after}}
		pcm, err := l.audio(j)
		if err != nil {
			return err
		}
		s.run(j, pcm)
	}
	if s.done == 0 || s.failed != 0 {
		return fmt.Errorf("flagged %d of %d cases", s.failed, s.done)
	}
	return nil
}
