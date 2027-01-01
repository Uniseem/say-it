package server

import (
	"context"
	"fmt"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Uniseem/say-it/internal/client"
	. "github.com/Uniseem/say-it/internal/protocol"
)

type editExample struct{ original, spoken, result string }

func (x editExample) record(id string) Record {
	return Record{Start: Start{ID: id, Mode: "edit", Selection: x.original}, Raw: x.spoken, Text: x.result, Outcome: "applied"}
}

func neutralEdits() []editExample {
	return []editExample{
		{"请发送报告。", "翻译成英文。", "Please send the report."},
		{"周三开会。", "这次改到周四。", "周四开会。"},
		{"上海", "把目的地换成南京。", "南京"},
		{"拿资料。", "语气客气一点。", "麻烦您取一下资料。"},
		{"昨天与客户沟通了项目的交付时间。", "精简一下。", "昨天与客户确认了交期。"},
		{"红色，绿色，蓝色。", "用列表表示。", "- 红色\n- 绿色\n- 蓝色"},
		{"我们决定把代码放在GitHub上。", "用另一个平台，换成Gitea。", "我们决定把代码放在Gitea上。"},
		{"未完成", "状态改成完成。", "完成"},
		{"九点出发。", "往后推半小时。", "九点半出发。"},
		{"hello", "把整段都转成大写。", "HELLO"},
	}
}
func TestLiveReviewMatrix(t *testing.T) {
	cfg := testEditor(t)
	tests := []struct {
		name  string
		edits []editExample
		words []string
	}{
		{"neutral", nil, nil},
		{"spelled", []editExample{{"Git tea", "这个拼错了，应该是 G I T E A，首字母大写。", "Gitea"}}, []string{"Gitea"}},
		{"two corrections", []editExample{{"Git tea 和 Code X", "这两个名称都拼错了，分别拼作 G I T E A 和 C O D E X。", "Gitea 和 Codex"}}, []string{"Gitea", "Codex"}},
		{"capitalization", []editExample{{"github", "品牌名大小写错了，应该写成 GitHub。", "GitHub"}}, []string{"GitHub"}},
		{"multiple records", []editExample{{"今天介绍 My Go。", "框架名字纠正一下，拼成 MyGo。", "今天介绍 MyGo。"}, {"打字脚本", "名称写错了，正确拼写是 TypeScript。", "TypeScript"}}, []string{"MyGo", "TypeScript"}},
		{"proper name", []editExample{{"杭州西胡", "最后一个字写错了，是湖水的湖，全名是西湖。", "杭州西湖"}}, []string{"西湖"}},
		{"new facts", []editExample{{"刘老师", "联系人换成吴老师。", "吴老师"}, {"我住在苏州。", "把地址换成北京。", "我住在北京。"}}, nil},
		{"formatting", []editExample{{"React", "用反引号包起来。", "`React`"}, {"abc", "每个字母之间加个空格。", "a b c"}}, nil},
		{"translation", []editExample{{"人工智能", "翻译成英语。", "Artificial intelligence"}, {"New York", "翻成汉语。", "纽约"}}, nil},
		{"no correction", []editExample{{"新标题", "改个标题，叫作晨间随笔。", "晨间随笔"}, {"答复", "原样保留这条消息，不要记入词典。", "答复"}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			examples := neutralEdits()
			copy(examples, tt.edits)
			rows := make([]Record, len(examples))
			for i, x := range examples {
				rows[i] = x.record(fmt.Sprint(i))
			}
			got, e := review(t.Context(), cfg, rows)
			if e != nil {
				t.Fatal(e)
			}
			words := map[string]bool{}
			for _, p := range got {
				if p.Position < 1 || p.Position > len(tt.edits) || !strings.Contains(rows[p.Position-1].Text, p.Word) {
					t.Errorf("bad evidence: %+v", p)
					continue
				}
				words[p.Word] = true
			}
			t.Log("proposals", got)
			if !slices.Equal(slices.Sorted(maps.Keys(words)), slices.Sorted(slices.Values(tt.words))) {
				t.Errorf("want %v got %v", tt.words, words)
			}
		})
	}
}
func TestLiveReviewQueue(t *testing.T) {
	cfg := testEditor(t)
	a := testAPI(t)
	if err := a.set("models", cfg); err != nil {
		t.Fatal(err)
	}
	v := a.settings()
	for i := range 200 {
		v.Terms = append(v.Terms, Term{Word: fmt.Sprintf("Manual%03d", i), Enabled: true})
	}
	if e := a.save(v, nil); e != nil {
		t.Fatal(e)
	}
	a.tokens["review"] = time.Now().Add(time.Hour)
	srv := httptest.NewServer(a)
	defer srv.Close()
	cl := client.Client{URL: srv.URL, Token: "review"}
	ctx, stop := context.WithTimeout(t.Context(), 45*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); a.Worker(ctx) }()
	defer func() { stop(); <-done }()
	edit := editExample{"Git tea 和 Code X", "名字写错了，正确拼写分别是 Gitea 和 Codex。", "Gitea 和 Codex"}
	entries := neutralEdits()
	confirm := func(id string, x editExample, outcome string) {
		a.mu.Lock()
		a.pending[id] = x.record(id)
		a.mu.Unlock()
		for range 2 {
			if e := cl.Call(ctx, "confirm", M{"ID": id, "Outcome": outcome}, nil); e != nil {
				t.Fatal(e)
			}
		}
	}
	confirm("copy", edit, "copy")
	for i := range 9 {
		confirm(fmt.Sprint(i), entries[i], "applied")
	}
	a.mu.Lock()
	n := len(a.batch())
	a.mu.Unlock()
	if n != 9 {
		t.Fatal("review ran too soon", n)
	}
	confirm("9", edit, "applied")
	for i := range 9 {
		confirm(fmt.Sprint(i+10), entries[i], "applied")
	}
	confirm("19", edit, "applied")
	confirm("20", entries[1], "applied")
	for {
		a.mu.Lock()
		state := a.agentStatus
		remaining := len(a.batch())
		v = a.settings()
		a.mu.Unlock()
		if remaining == 1 {
			break
		}
		if strings.Contains(state, "未完成") {
			t.Fatal(state)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err(), state)
		case <-time.After(100 * time.Millisecond):
		}
	}
	if len(v.Terms) != 200 {
		t.Fatal("overflow", len(v.Terms))
	}
	learned := map[string]int{}
	for _, x := range v.Terms {
		if x.Origin == "agent" {
			learned[x.Word] = x.Count
		}
	}
	t.Log("terms", len(v.Terms), "learned", learned)
	if !maps.Equal(learned, map[string]int{"Gitea": 2, "Codex": 2}) {
		t.Fatal("unexpected learning")
	}
}
