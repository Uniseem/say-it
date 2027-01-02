package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Vary the facts independently of how each speaker phrases the request.
// Assertions cover retained and retracted facts, not exact punctuation.
func expandedCorpus() []speechCase {
	cities := strings.Fields("北京 上海 广州 深圳 南京 苏州 杭州 成都 重庆 西安 武汉 天津 青岛 大连 厦门 福州 济南 宁波 郑州 长沙 昆明 贵阳 南宁 兰州 太原 合肥 哈尔滨 沈阳 长春 无锡 佛山 东莞 珠海 桂林 洛阳 烟台 海口 三亚 西宁 温州 南昌 泉州 扬州 常州 嘉兴 绍兴 徐州 石家庄")
	citiesEN := strings.Fields("London Paris Berlin Boston Tokyo Sydney Madrid Rome Toronto Vienna Dublin Seattle")
	days := strings.Fields("周一 周二 周三 周四 周五 周六")
	weekdays := strings.Fields("Monday Tuesday Wednesday Thursday Friday Saturday")
	nouns := strings.Fields("报告 合同 文件 照片 样品 资料 发票 图纸 订单 书籍 项目 预算")
	tools := strings.Fields("Windows Python Java Linux Google Microsoft GitHub Docker Excel Chrome Android Apple")
	const places = "前台 书店 车站 超市 公园 餐厅 机场 酒店"
	scenes := strings.Fields(places)
	names := strings.Fields("小陈 小李 小王 小刘 小赵 小杨 小吴 小周")
	var rows []speechCase
	for i, city := range cities {
		next := cities[(i+7)%len(cities)]
		old := cities[(i+19)%len(cities)]
		day := days[i%6]
		dayAlt := "(周|星期)(" + strings.TrimPrefix(day, "周") + "|" + fmt.Sprint(i%6+1) + ")"
		item := nouns[i/4]
		place := scenes[i%8]
		person := names[i/6]
		pick := func(ss ...string) string { return ss[(i+i/6)%len(ss)] }
		add := func(group, text string, wants ...string) *speechCase {
			rows = append(rows, speechCase{ID: fmt.Sprintf("%s_%02d", group, i), Text: text, Require: wants})
			return &rows[len(rows)-1]
		}
		add("brief", pick("去", "到", "我在", "你好，")+city+"。", city)
		add("statement", day+"去"+city+pick("出差。", "参观工厂。", "参加培训。", "看望朋友。"), dayAlt, city)
		add("spoken", pick("嗯，就是那个，", "呃，我觉得吧，", "那个，怎么说呢，", "喂，喂，")+"咱们还是先去"+city+"的"+place+"看看吧。", city, place)
		add("disfluency", pick("我我我", "我，呃，我", "我刚才，我刚才", "我，我是说我")+"在"+city+"见到了"+person+"。", city, person)
		add("uncertain", pick("可能", "也许", "大概", "或许")+day+"会到"+city+"，还没确定。", city, "可能|也许|大概|或许|没(有)?确定|不确定|未定|说不准")
		add("negative", "请"+pick("不要", "别", "千万不要", "先别")+"把"+item+"寄到"+city+"，等我的通知。", city, item, "别|不要|不必|勿|暂缓|先不|暂停|禁止")
		add("question", pick("你知道", "请问", "能告诉我", "想问一下")+city+"的"+place+"怎么走吗？", city, place, "怎么|如何|路线|哪")
		add("literal", pick("请把这句话翻译成英文，", "帮我翻译成英语，", "把下面这句话翻成英文，", "请用英语说，")+day+"我们去"+city+"。", city, "翻译|翻成|英语|英文")
		add("request", pick("只回复", "请只输出", "不用解释，只说", "只需要回答")+city+"这一个地名。", city, "回复|输出|说|回答")
		add("switch", "我们去"+city+pick("，不对，改去", "。说错了，是去", "。等一下，改成去", "，啊不，最终去")+next+"开会。", next).Reject = city
		add("multiple", "先订去"+old+"的票，哦，不对，换成"+city+"，等等，最后确定去"+next+"。", next).Reject = old + "|" + city
		add("distinct", pick("上个月", "去年", "上次", "昨天")+"去了"+city+"，这次去"+next+"，以后再去"+old+"。", city, next, old)
		add("reason", "原来安排在"+city+"见面，不对，"+city+"这几天有暴雨，改到"+next+"见面。", next, "暴雨|大雨")
		add("spelling", "请用"+tools[i/4]+pick("整理", "处理", "查看", "打开")+city+"的"+item+"。", tools[i/4], city).Word = tools[i/4]
		add("english_travel", pick("I will visit ", "We are leaving for ", "We plan to arrive in ", "Please book a flight to ")+citiesEN[i/4]+" on "+weekdays[i%4]+".", citiesEN[i/4], weekdays[i%4])
		add("english_fix", "Let's meet in "+citiesEN[i/4]+" on "+weekdays[i%4]+". Sorry, I meant "+citiesEN[(i/4+3)%12]+".", citiesEN[(i/4+3)%12], weekdays[i%4]).Reject = citiesEN[i/4]
		add("edit_location", "把"+city+"换成"+next+"，别的地方不动。", next, dayAlt, place).Selection = day + "在" + city + "的" + place + "碰面。"
		rows[len(rows)-1].Reject = city
		add("edit_delete", "去掉"+city+"这个地名，其他内容保留。", item, "确认").Selection = city + item + "已经确认。"
		rows[len(rows)-1].Reject = city
		add("edit_language", "请翻译成英文，保留"+city+"这个地名的中文写法。", city, "meeting|meet|conference|session|gather").Selection = "明天在" + city + "开会。"
		add("formal", "咱们"+day+"在"+city+"一起把"+item+"检查一下呗。", dayAlt, city, item).Style = "正式"
		add("outline", "这次旅行有三站，第一站是"+city+"，第二站是"+next+"，第三站是"+old+"。", city, next, old).Style = "结构化"
		if i%2 == 0 {
			rows[len(rows)-1].Format = "Markdown"
		}
		add("narrative", "各位同事，关于"+city+"的项目，我再说明一下。"+day+"上午我们先去"+place+"集合，然后由"+person+"来介绍项目进展。午饭后一起检查"+item+"。如果时间不够，剩下的部分留到第二天继续。", city, place, person, item, "第二天|次日|隔天")
	}
	return rows
}

type speechCase struct {
	ID, Text                               string
	Require                                []string
	Reject, Word, Style, Format, Selection string
}

func (c speechCase) check(text string) string {
	if c.ID == "edit_case" && text != "HELLO WORLD" {
		return "case"
	}
	if strings.Contains(text, "[[APPEND]]") || strings.Contains(text, "[[REVISE]]") {
		return "marker"
	}
	for _, p := range c.Require {
		if !regexp.MustCompile("(?i)(" + p + ")").MatchString(text) {
			return "missing " + p
		}
	}
	if c.Reject != "" && regexp.MustCompile("(?i)("+c.Reject+")").MatchString(text) {
		return "unexpected " + c.Reject
	}
	return ""
}

//go:embed testdata/speech.json
var examples []byte

func corpus() []speechCase {
	var cases []speechCase
	if err := json.Unmarshal(examples, &cases); err != nil {
		panic(err)
	}
	return cases
}

type job struct {
	speechCase
	Voice, Language            string
	Rate, Gain, Noise          float64
	Lead, Gap, Tail            int
	Live                       bool
	Parts                      []string
	DropMS, CancelMS, SwitchMS int
	Expected                   string
}

func (j job) english() bool { return strings.HasPrefix(j.ID, "english_") }

// Build distinct messages around the tested fact. Prefixes and trailing
// clauses are spoken, not written into the prompts or expected answers.
func mix(c speechCase, i, n int) job {
	j := job{speechCase: c, Rate: 0.48, Gain: 1, Language: "zh-Hans"}
	english := j.english()
	if english {
		j.Language = "en"
	}
	if n > 0 {
		j.ID = fmt.Sprintf("%s_v%d", j.ID, n)
		hour := []string{"早上八点", "下午两点半", "今天中午", "明天十点", "晚上七点", "下个月初", "周末", "假期结束前"}[(i+n)%8]
		topic := strings.Fields("采购 培训 客户服务 产品设计 交通 后勤 活动安排 方案评审 社区服务 外地出差 软件开发 旅行计划")[(i*7+n)%12]
		person := strings.Fields("小王 老周 陈老师 同事们 大家 朋友们 李经理 组长")[(i*5+n)%8]
		var extra string
		suffix := false
		if j.Selection != "" {
			extra = []string{"", "嗯，请帮我处理一下。", "只修改我选中的这段话。", "那个，其他内容不要动。", "麻烦你了。", "我再说一遍我的要求。", "请直接给我改好的内容。", "嗯，我的意思是下面这样。", "不要额外解释。", "注意哦，只改这一处。"}[n]
			suffix = n == 3 || n == 4 || n == 6 || n == 8
		} else if english {
			extra = []string{"", "Well, I have an update.", "Please take a note.", "I will be back in an hour.", "This is about the research trip.", "Um, let me check my calendar.", "The tickets are refundable.", "Oh, and bring a notebook.", "We can discuss the costs later.", "Please send a confirmation by email."}[n]
			suffix = n == 3 || n >= 6
		} else {
			extra = []string{"", person + "，你好。", "嗯，那个，关于" + topic + "，我想补充一点。", "请在" + hour + "之前回复。", "请在群里确认，别忘了带上充电器。", "这件事跟" + topic + "有关，我们稍后再讨论。", "资料已经放在共享文件夹里，文件格式是 PDF。", "嗯，先这样吧，还有疑问的话随时联系我。", "先等一下，我看看笔记。哦，找到了。", "顺便提醒一下，" + hour + "有个电话会议，会议链接会单独发给大家。"}[n]
			suffix = n == 3 || n == 4 || n == 6 || n == 7 || n == 9
		}
		j.Parts = []string{extra, c.Text}
		if suffix {
			j.Parts = []string{c.Text, extra}
		}
		j.Text = strings.Join(j.Parts, " ")
		if n == 4 || n == 8 || n == 9 {
			j.Gap = []int{200, 900, 1800, 3100}[(i+n)%4]
		} else {
			j.Parts = nil
		}
		j.Voice = "Tingting"
		if (i+n)%4 == 0 {
			j.Voice = "Meijia"
		}
		if english {
			j.Voice = "Samantha"
		}
		j.Rate = []float64{0.41, 0.455, 0.49, 0.535, 0.565}[(i+n)%5]
		j.Gain = []float64{1, 0.6, 0.2, 0.05, 1.25, 0.82, 1}[(i+3*n)%7]
		if (i+3*n)%11 == 0 {
			j.Noise = 0.002
		}
		if n == 3 || n == 7 {
			j.Lead = []int{80, 420, 1600, 2800}[(i+n)%4]
			j.Tail = []int{0, 180, 600, 1600}[(i+n)%4]
		}
	} else {
		voices := []string{"Cherry", "Ethan", "Serena", "Moon", "Chelsie", "Vivian"}
		j.Voice = voices[(i+i/6)%len(voices)]
	}
	j.Live = (i+3*n)%9 == 0 || n == 0 && i%3 == 1 || j.Gap >= 900 && (i+n)%4 == 1
	return j
}
func volume() []job {
	base := corpus()
	singles := len(base)
	base = append(base, expandedCorpus()...)
	var all []job
	for i, c := range base {
		all = append(all, mix(c, i, 0))
		if i < singles {
			continue
		}
		for n := 1; n <= 9; n++ {
			all = append(all, mix(c, i, n))
		}
	}
	return all
}

//go:embed testdata/edge.json
var edgeData []byte

func challenges() []job {
	var list []speechCase
	if e := json.Unmarshal(edgeData, &list); e != nil {
		panic(e)
	}
	jobs := make([]job, 0, 2*len(list))
	for i, c := range list {
		j := mix(c, i, 0)
		j.Voice = "Tingting"
		if j.english() {
			j.Voice = "Samantha"
		}
		j.Live = false
		j.Rate = 0.47
		jobs = append(jobs, j)
		live := mix(c, i, 0)
		live.Live = true
		live.ID += "_live"
		jobs = append(jobs, live)
	}
	return jobs
}
