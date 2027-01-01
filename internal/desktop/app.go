//go:build darwin || windows

package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Uniseem/say-it/internal/client"
	. "github.com/Uniseem/say-it/internal/protocol"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type target struct {
	id, text       string
	offset, length int64
	has, blocked   bool
}
type config struct {
	Address, Shortcut, Device, Style, Format string
	Hold                                     bool
}
type app struct {
	draft                                                                                     *ui.Signal[revision]
	diffInfo                                                                                  *ui.Signal[string]
	placement                                                                                 *mygo.Rectangle
	terms                                                                                     *ui.Signal[[]Term]
	word, wave, expand                                                                        *ui.Signal[string]
	main, panel                                                                               *mygo.Window
	path, registered, key                                                                     string
	cl                                                                                        client.Client
	settings                                                                                  Settings
	microphones                                                                               map[string]string
	url, password, device, language, pref, style, format, message, stage, custom, instruction *ui.Signal[string]
	shortcuts                                                                                 *ui.Signal[ui.KeyShortcut]
	styles                                                                                    *ui.Signal[[]string]
	hold, ready, canLocal, canCopy, canRetry, recording                                       *ui.Signal[bool]
	ticker                                                                                    *time.Ticker
	syncAfter                                                                                 time.Time
	busy, pressed                                                                             bool
	round                                                                                     *round
}
type round struct {
	acceptedSource, acceptedText string
	raw                          string
	revision                     revision
	until, hideAt                time.Time
	applied                      bool
	Start
	target               target
	start, stopped       time.Time
	cancel               context.CancelFunc
	finish               func()
	opts                 chan Start
	local, result, cloud string
	full                 string
	expanded             bool
	failed, offline      bool
	retry                chan struct{}
}

var languages = map[string]string{"中文简体 · 中英混排": "zh-Hans", "中文繁體": "zh-Hant", "English": "en", "Русский": "ru", "Українська": "uk"}

func str(x string) *ui.Signal[string] { return ui.NewSignal(x) }
func Run() {
	mygo.App.WhenReady(func() {
		dir, _ := os.UserConfigDir()
		path := filepath.Join(dir, "Say It", "device.json")
		c := config{Address: "http://127.0.0.1:8790", Shortcut: "Alt+Shift+Space", Device: "系统默认", Style: "自然", Format: "纯文本", Hold: true}
		b, _ := os.ReadFile(path)
		json.Unmarshal(b, &c)
		shortcut, _ := ui.ParseKeyShortcut(c.Shortcut)
		m := devices()
		if _, ok := m[c.Device]; !ok {
			c.Device = "系统默认"
		}
		a := &app{word: str(""), wave: str(""), expand: str("展开"), terms: ui.NewSignalFunc([]Term{}, slices.Equal[[]Term]), path: path, microphones: m, url: str(c.Address), password: str(""), device: str(c.Device), language: str("中文简体 · 中英混排"), pref: str(""), style: str(c.Style), format: str(c.Format), message: str("首次使用请打开管理后台，设置密码并连接两个模型。"), stage: str(""), draft: ui.NewSignal(revision{}), diffInfo: str(""), custom: str(""), instruction: str(""), shortcuts: ui.NewSignal(shortcut), styles: ui.NewSignalFunc([]string{"自然", "正式", "简洁", "结构化"}, slices.Equal[[]string]), hold: ui.NewSignal(c.Hold), ready: ui.NewSignal(false), canLocal: ui.NewSignal(false), canCopy: ui.NewSignal(false), canRetry: ui.NewSignal(false), recording: ui.NewSignal(false)}
		a.main = mygo.NewWindow(mygo.WindowOptions{Title: "Say It", Width: 550, Height: 660, Content: ui.View(a.view)})
		a.main.OnClosed(func() { a.dismiss(); mygo.App.Quit() })
		a.panel = mygo.NewWindow(mygo.WindowOptions{Title: "Say It · Voice", Panel: true, Hidden: true, DisableFocus: true, AlwaysOnTop: true, SkipTaskbar: true, Transparent: true, Frameless: true, CornerRadius: 18, Width: 560, Height: 178, Content: ui.View(a.overlay)})
		a.ticker = time.NewTicker(250 * time.Millisecond)
		go func() {
			ticker := a.ticker
			defer ticker.Stop()
			for range ticker.C {
				a.main.Update(a.tick)
			}
		}()
		go func() {
			for {
				time.Sleep(6 * time.Second)
				a.main.Update(func() {
					if a.ready.Peek() && !a.busy && a.round == nil {
						a.sync(false)
					}
				})
			}
		}()
	})
	mygo.App.Run()
}
func row(fn func())  { ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Width(s.Fill)).Children(fn) }
func title(t string) { ui.Text(t).Style(s.FontSize(18)) }
func hint(t string)  { ui.Text(t).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted)) }
func (a *app) view() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Padding(26), s.Gap(14), s.Width(s.Fill)).Children(func() {
			row(func() {
				ui.Text("Say It").Style(s.FontSize(30), s.Grow(1))
				ui.Button("管理后台 ↗").OnClick(func() {
					if u, e := Address(a.url.Peek()); e == nil {
						mygo.Shell.OpenExternal(u)
					}
				})
			})
			ui.Text(a.message).Style(s.FontSize(14))
			ui.Show(func() bool { return !a.ready.Get() }, func() {
				title("01    连接你的服务")
				ui.TextInput(a.url).Placeholder("https://example.com").Label("服务地址").Style(s.Width(s.Fill))
				ui.TextInput(a.password).Password(true).Placeholder("服务密码").Style(s.Width(s.Fill))
				hint("HTTP 会明文传输密码和内容，公网请使用 HTTPS。")
				ui.Button("连接").OnClick(a.login)
			})
			title("02    设置录音快捷键")
			hint("选一个功能键，或按下修饰键加空格、字母或数字。")
			row(func() {
				ui.ShortcutRecorder(a.shortcuts).Label("录音快捷键").Style(s.Width(200))
				ui.Switch(a.hold, "按住说话，松开结束")
			})
			hint("关闭后按一次开始，再按一次结束。按 Esc 取消。")
			row(func() {
				ui.Text("输入设备")
				ui.Select(a.device, slices.Sorted(maps.Keys(a.microphones))).Style(s.Grow(1))
			})
			ui.Show(func() bool { return a.ready.Get() }, func() {
				ui.Button("授权并启用快捷键").OnClick(a.enable)
				title("03    选择输出方式")
				a.options()
				row(func() {
					ui.Text("主语言")
					ui.Select(a.language, slices.Sorted(maps.Keys(languages))).Style(s.Grow(1))
				})
				ui.TextInput(a.pref).Placeholder("全局偏好，例如句末加句号").Style(s.Width(s.Fill))
				ui.Button("重新载入云端设置").OnClick(func() {
					if !a.busy && a.round == nil {
						a.apply(a.settings)
						a.sync(false)
					}
				})
				title("新建写作风格")
				ui.TextInput(a.custom).Placeholder("名称").Style(s.Width(s.Fill))
				ui.TextArea(a.instruction).Style(s.Height(70), s.Width(s.Fill))
				row(func() {
					ui.Button("创建并同步").OnClick(a.createStyle)
					ui.Button("断开连接").OnClick(func() {
						if a.round != nil || a.busy {
							return
						}
						mygo.GlobalShortcut.Unregister(a.registered)
						a.registered = ""
						cl := a.cl
						go cl.Call(context.Background(), "logout", struct{}{}, nil)
						a.cl = client.Client{}
						a.ready.Set(false)
						a.message.Set("已断开连接")
					})
				})
				title("个人词典")
				hint("最多 200 条。超出后自动压缩，手动添加的词也参与。")
				row(func() {
					ui.TextInput(a.word).Placeholder("词条或替换后的拼写").Style(s.Grow(1))
					ui.Button("添加").OnClick(func() { a.changeTerm("", "write") })
				})
				ui.For(a.terms, func(t Term) Term { return t }, func(t Term) {
					row(func() {
						ui.Text(t.Word).Style(s.Grow(1))
						ui.Button(map[bool]string{true: "停用", false: "启用"}[t.Enabled]).OnClick(func() { a.changeTerm(t.Word, "toggle") })
						ui.Button("替换").OnClick(func() { a.changeTerm(t.Word, "write") })
						ui.Button("删除").OnClick(func() { a.changeTerm(t.Word, "delete") })
					})
				})

			})
		})
	})
}
func (a *app) options() {
	row(func() {
		ui.Select(a.style, a.styles).Label("风格").Style(s.Width(154))
		ui.Select(a.format, []string{"纯文本", "Markdown"}).Label("格式").Style(s.Width(130))
	})
}
func (a *app) overlay() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(18), s.Padding(16, 20), s.Gap(9), s.Background(s.Hex("#202328"))).Children(func() {
		row(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Grow(1), s.Height(30)).DragWindow().Children(func() {
				ui.Text("⠿").Style(s.FontSize(21), s.TextColor(s.Hex("#A0A9B5")))
				ui.Text(a.stage).Style(s.TextColor(s.Hex("#91E3C5")), s.Grow(1))
				ui.Text(a.diffInfo).Style(s.TextColor(s.Hex("#D4DBE3")))
			})
			ui.Show(func() bool { return a.canLocal.Get() }, func() { ui.Button("使用本地结果").OnClick(a.useLocal) })
			ui.Show(func() bool { return a.canRetry.Get() }, func() {
				ui.Button("重试").OnClick(func() {
					if r := a.round; r != nil {
						select {
						case r.retry <- struct{}{}:
							a.canRetry.Set(false)
							a.stage.Set("正在重试…")
						default:
						}
					}
				})
			})
			ui.Show(func() bool { return a.canCopy.Get() }, func() { ui.Button("复制").OnClick(a.copyResult) })
			ui.Show(func() bool { return a.recording.Get() }, func() { ui.Button("结束").OnClick(a.stop) })
			ui.Button("关闭").OnClick(a.dismiss)
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Spans(func() []ui.Span { return a.draft.Get().spans() }).Style(s.TextColor(s.Hex("#FAFAFA")), s.Width(s.Fill), s.FontSize(18)).ContentTransition(morph)
		})
		row(func() {
			ui.Select(a.style, a.styles).Label("风格").Style(s.Width(132))
			ui.Select(a.format, []string{"纯文本", "Markdown"}).Label("格式").Style(s.Width(114))
			ui.Text(a.wave).Style(s.TextColor(s.Hex("#91E3C5")), s.Grow(1))
			ui.Button(a.expand).OnClick(a.togglePanel)
		})
	})
}
func (a *app) save() {
	c := config{a.cl.URL, a.shortcuts.Peek().Accelerator(), a.device.Peek(), a.style.Peek(), a.format.Peek(), a.hold.Peek()}
	b, _ := json.Marshal(c)
	if os.MkdirAll(filepath.Dir(a.path), 0700) != nil || os.WriteFile(a.path, b, 0600) != nil {
		a.message.Set("无法保存设备配置")
	}
}
func (a *app) login() {
	if a.busy {
		return
	}
	addr, e := Address(a.url.Peek())
	if e != nil {
		a.message.Set("地址格式错误")
		return
	}
	probe := !strings.Contains(a.url.Peek(), "://")
	a.url.Set(addr)
	cl := client.Client{URL: addr}
	pwd := a.password.Peek()
	a.password.Set("")
	a.busy = true
	a.message.Set("正在连接…")
	go func() {
		var auth struct{ Token string }
		var e error
		if probe {
			var status struct{ Setup bool }
			if cl.Call(context.Background(), "status", nil, &status) != nil {
				e = fmt.Errorf("无法通过 HTTPS 连接。若服务只支持 HTTP，请明确输入 http:// 地址")
			}
		}
		if e == nil {
			e = cl.Call(context.Background(), "login", map[string]string{"Password": pwd}, &auth)
		}
		cl.Token = auth.Token
		var cfg Settings
		if e == nil {
			e = cl.Call(context.Background(), "settings", nil, &cfg)
		}
		a.main.Update(func() {
			a.busy = false
			if e != nil {
				a.message.Set(e.Error())
				return
			}
			a.cl = cl
			a.ready.Set(true)
			a.apply(cfg)
			a.message.Set("已连接。请确认快捷键并启用录音。")
			a.save()
			if cfg.Language == "" {
				a.sync(true)
			}
		})
	}()
}
func (a *app) apply(v Settings) {
	a.syncAfter = time.Time{}
	a.settings = v
	a.terms.Set(v.Terms)
	a.pref.Set(v.Preferences)
	for name, code := range languages {
		if code == v.Language {
			a.language.Set(name)
		}
	}
	styles := []string{"自然", "正式", "简洁", "结构化"}
	for _, k := range slices.Sorted(maps.Keys(v.Styles)) {
		styles = append(styles, v.Styles[k].Name)
	}
	a.styles.Set(styles)
	if !slices.Contains(styles, a.style.Peek()) {
		a.style.Set("自然")
	}
}
func (a *app) createStyle() {
	name := strings.TrimSpace(a.custom.Peek())
	if a.busy || a.round != nil || name == "" || a.instruction.Peek() == "" || slices.Contains(a.styles.Peek(), name) {
		a.message.Set("请填写不重复的名称和风格说明")
		return
	}
	v := a.settings
	v.Styles = maps.Clone(v.Styles)
	v.Styles[name] = Style{Name: name, Instruction: a.instruction.Peek()}
	a.update(v, true, name)
}
func (a *app) sync(write bool) {
	if a.busy || a.round != nil {
		return
	}
	v := a.settings
	if !write && (a.pref.Peek() != v.Preferences || languages[a.language.Peek()] != v.Language) {
		return
	}
	a.update(v, write, "")
}
func (a *app) update(v Settings, write bool, name string) {
	var input any
	if write {
		v.Language = languages[a.language.Peek()]
		v.Preferences = a.pref.Peek()
		v.Device = "Desktop"
		input = v
	}
	a.busy = true
	cl := a.cl
	go func() {
		var fresh Settings
		e := cl.Call(context.Background(), "settings", input, &fresh)
		a.main.Update(func() {
			a.busy = false
			if e != nil {
				a.message.Set(e.Error())
				a.syncAfter = time.Now().Add(15 * time.Second)
				return
			}
			if fresh.Rev > v.Rev && a.round == nil {
				pref, lang := a.pref.Peek(), a.language.Peek()
				a.apply(fresh)
				if pref != v.Preferences {
					a.pref.Set(pref)
				}
				if languages[lang] != v.Language {
					a.language.Set(lang)
				}
				if name != "" {
					a.custom.Set("")
					a.instruction.Set("")
					a.style.Set(name)
				}
				a.save()
				a.message.Set(fmt.Sprintf("已同步 · 版本 %d", fresh.Rev))
			}
		})
	}()
}

var validKey = regexp.MustCompile("^(F([1-9]|1[0-9]|20)|([A-Za-z]+[+])+(Space|[A-Z0-9]|F([1-9]|1[0-9]|20)))$")

func (a *app) enable() {
	if a.round != nil {
		return
	}
	k := a.shortcuts.Peek().Accelerator()
	if !validKey.MatchString(k) {
		a.message.Set("请选择功能键或组合键")
		return
	}
	if e := permissions(); e != nil {
		a.message.Set(e.Error())
		return
	}
	if k != a.registered {
		if e := mygo.GlobalShortcut.Register(k, a.trigger); e != nil {
			a.message.Set("快捷键已被占用")
			return
		}
		if a.registered != "" {
			mygo.GlobalShortcut.Unregister(a.registered)
		}
		a.registered = k
		a.key = k[strings.LastIndex(k, "+")+1:]
	}
	a.save()
	a.message.Set("已启用 " + a.shortcuts.Peek().String() + " · 选中文字后说话即可修改")
}

func (a *app) changeTerm(existing, action string) {
	if a.busy || a.round != nil {
		return
	}
	v := a.settings
	v.Terms = slices.Clone(v.Terms)
	pos := -1
	word := strings.TrimSpace(a.word.Peek())
	for i, t := range v.Terms {
		if t.Word == existing {
			pos = i
		}
		if action == "write" && word == t.Word {
			a.message.Set("该词条已存在")
			return
		}
	}
	if existing != "" && pos < 0 {
		return
	}
	switch action {
	case "delete":
		v.Terms = slices.Delete(v.Terms, pos, pos+1)
	case "toggle":
		v.Terms[pos].Enabled = !v.Terms[pos].Enabled
	case "write":
		if word == "" || len([]rune(word)) > 100 {
			a.message.Set("请输入 1 到 100 个字符的词条")
			return
		}
		term := Term{Word: word, Enabled: true}
		if pos < 0 {
			v.Terms = append(v.Terms, term)
		} else {
			v.Terms[pos] = term
		}
		a.word.Set("")
	}
	a.update(v, true, "")
}
