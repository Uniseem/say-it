package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/Uniseem/say-it/internal/asr"
	. "github.com/Uniseem/say-it/internal/protocol"
	"golang.org/x/crypto/bcrypt"
	"io"
	"net/http"
	"net/url"
	"os"

	"strconv"
	"strings"
	"sync"
	"time"
)

type M = map[string]any
type API struct {
	*store
	mu          sync.Mutex
	tokens      map[string]time.Time
	devices     map[string]bool
	compress    func(context.Context, models, []Term) ([]Term, error)
	compressing bool
	failures    []time.Time
	agentStatus string
	handler     http.Handler
	wake        chan struct{}
}

func New(dir string, assets http.Handler) (*API, error) {
	db, e := open(dir)
	if e != nil {
		return nil, e
	}
	a := &API{wake: make(chan struct{}, 1), store: db, tokens: map[string]time.Time{}, devices: map[string]bool{}, compress: compressDictionary, handler: assets}
	return a, nil
}
func (a *API) Close()                             { a.db.Close() }
func write(w http.ResponseWriter, n int, v any)   { w.WriteHeader(n); json.NewEncoder(w).Encode(v) }
func fail(w http.ResponseWriter, n int, s string) { write(w, n, M{"error": s}) }
func (a *API) Initialized() (bool, error) {
	var exists bool
	err := a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM kv WHERE k='password')").Scan(&exists)
	return exists, err
}

// Initialization must never replace a password, even if two processes share the volume.
func (a *API) Initialize(password []byte) error {
	if len(password) < 8 || len(password) > 72 || len(bytes.TrimSpace(password)) == 0 || !utf8.Valid(password) {
		return errors.New("service password must contain 8 to 72 UTF-8 bytes and cannot be blank")
	}
	hash, err := bcrypt.GenerateFromPassword(password, 12)
	if err != nil {
		return err
	}
	result, err := a.db.Exec("INSERT OR IGNORE INTO kv(k,v) VALUES('password',?)", encode(string(hash)))
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("service password is already configured")
	}
	return nil
}

func deployment() string {
	if os.Getenv("SAYIT_DEPLOYMENT") == "compose" {
		return "compose"
	}
	return "cli"
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Password string
		Setup    bool
		Desktop  bool
	}
	if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&b) != nil || len(b.Password) < 1 || len(b.Password) > 72 {
		fail(w, 400, "请输入密码")
		return
	}
	now := time.Now()
	for len(a.failures) > 0 && now.Sub(a.failures[0]) > time.Minute {
		a.failures = a.failures[1:]
	}
	if len(a.failures) >= 12 {
		fail(w, 429, "请稍后重试")
		return
	}
	var hash string
	if b.Setup || !a.get("password", &hash) || bcrypt.CompareHashAndPassword([]byte(hash), []byte(b.Password)) != nil {
		a.failures = append(a.failures, now)
		fail(w, 401, "密码错误或已初始化")
		return
	}
	token := make([]byte, 32)
	rand.Read(token)
	s := hex.EncodeToString(token)
	a.tokens[s] = now.Add(30 * 24 * time.Hour)
	a.devices[s] = b.Desktop
	response := M{"token": s}
	if !b.Desktop && a.models().ASRKey == "" {
		response["onboarding"] = deployment()
	}
	write(w, 200, response)
}
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		a.handler.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if origin := r.Header.Get("Origin"); origin != "" {
		u, e := url.Parse(origin)
		if e != nil || !strings.EqualFold(u.Host, r.Host) {
			fail(w, 403, "Origin rejected")
			return
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	op := strings.TrimPrefix(r.URL.Path, "/api/")
	a.mu.Lock()
	locked := true
	unlock := func() {
		if locked {
			a.mu.Unlock()
			locked = false
		}
	}
	defer unlock()
	if op == "status" {
		ready, err := a.Initialized()
		if err != nil {
			fail(w, 503, "无法读取服务状态")
			return
		}
		write(w, 200, M{"setup": !ready})
		return
	}
	if op == "login" {
		a.login(w, r)
		return
	}
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if a.tokens[token].Before(time.Now()) {
		fail(w, 401, "请重新登录")
		return
	}
	var err error
	var data any = M{"ok": true}
	load := func(v any) bool {
		if json.NewDecoder(r.Body).Decode(v) != nil {
			fail(w, 400, "无效请求")
			return false
		}
		return true
	}
	switch r.Method + " " + op {
	case "POST logout":
		delete(a.tokens, token)
		delete(a.devices, token)
	case "POST revoke":
		a.tokens = map[string]time.Time{token: a.tokens[token]}
		a.devices = map[string]bool{token: a.devices[token]}
	case "POST password":
		var v struct{ Current, Password string }
		var hash string
		if !load(&v) {
			return
		}
		if !a.get("password", &hash) || bcrypt.CompareHashAndPassword([]byte(hash), []byte(v.Current)) != nil || len(v.Password) < 8 || len(v.Password) > 72 {
			fail(w, 400, "请核对原密码和新密码")
			return
		}
		var h []byte
		h, err = bcrypt.GenerateFromPassword([]byte(v.Password), 12)
		if err == nil {
			err = a.set("password", string(h))
			a.tokens = map[string]time.Time{}
			clear(a.devices)
		}
	case "GET settings":
		data = a.settings()
	case "POST settings":
		var v Settings
		if !load(&v) {
			return
		}
		err = a.save(v, nil)
		if errors.Is(err, conflict) {
			fail(w, 409, "另一台设备已更新，请重新载入或合并后保存")
			return
		}
		if err == nil {
			a.purge()
			data = a.settings()
		}
	case "GET versions":
		data, err = list[Settings](a.store, "SELECT body FROM versions ORDER BY rev DESC LIMIT 80")
	case "GET models":
		c := a.models()
		data = M{"Region": c.Region, "Workspace": c.Workspace, "StreamModel": c.StreamModel, "FileModel": c.FileModel, "StreamURL": c.StreamURL, "FileURL": c.FileURL, "Base": c.Base, "Model": c.Model, "HasASR": c.ASRKey != "", "HasLLM": c.LLMKey != "", "Agent": a.agentStatus}
	case "POST models", "POST check":
		old := a.models()
		v := models{StreamModel: old.StreamModel, FileModel: old.FileModel, StreamURL: old.StreamURL, FileURL: old.FileURL}
		if !load(&v) {
			return
		}
		v.normalize()
		before, after := old.recognizer(), v.recognizer()
		if v.ASRKey == "" && before.StreamURL == after.StreamURL && before.FileURL == after.FileURL {
			v.ASRKey = old.ASRKey
		}
		if v.LLMKey == "" && v.Base == old.Base {
			v.LLMKey = old.LLMKey
		}
		if u, err := url.Parse(v.Base); err == nil && strings.EqualFold(u.Hostname(), "api.deepseek.com") && v.LLMKey == "" {
			fail(w, 400, "请填写 DeepSeek API Key。")
			return
		}
		if !validModels(v) || v.ASRKey == "" {
			fail(w, 400, "请填写百炼密钥、两个识别模型名称，并检查地域、工作空间和接口地址。更改识别端点后需重新输入密钥。")
			return
		}
		if op == "models" {
			err = a.set("models", v)
		} else {
			unlock()
			ctx, stop := context.WithTimeout(r.Context(), 30*time.Second)
			defer stop()
			q := v.recognizer()
			ch := make(chan []byte, 1)
			ch <- make([]byte, asr.Second)
			close(ch)
			noop := func(string, bool) {}
			_, sErr := q.Stream(ctx, ch, noop)
			_, fErr := q.Recover(ctx, make([]byte, asr.Second), noop)
			lErr := chat(ctx, v, "Reply with OK.", "Test", func(string) {})
			data = M{"Realtime": sErr == nil, "File": fErr == nil, "LLM": lErr == nil}
		}
	case "GET history":
		a.purge()
		data, err = list[Record](a.store, "SELECT body FROM history ORDER BY ts DESC")
	case "POST delete":
		var body struct {
			IDs []string
			All bool
		}
		if !load(&body) {
			return
		}
		if body.All {
			_, err = a.db.Exec("DELETE FROM history")
		} else {
			for _, id := range body.IDs {
				if _, err = a.db.Exec("DELETE FROM history WHERE id=?", id); err != nil {
					break
				}
			}
		}
	case "POST redo":
		var b Start
		if !load(&b) {
			return
		}
		a.purge()
		var row string
		if a.db.QueryRow("SELECT body FROM history WHERE id=?", b.ID).Scan(&row) != nil {
			fail(w, 404, "未找到记录")
			return
		}
		var rec Record
		json.Unmarshal([]byte(row), &rec)
		rec.Style = b.Style
		rec.Format = b.Format
		cfg, settings := a.models(), a.settings()
		unlock()
		var text string
		text, err = rewrite(r.Context(), cfg, settings, rec.Start, rec.Raw, "", "", func(string, string) {})
		data = M{"Text": text}
	case "GET device", "POST device":
		if !a.devices[token] {
			fail(w, 403, "请从桌面端重新登录")
			return
		}
		var incoming deviceSync
		if r.Method == "POST" && !load(&incoming) {
			return
		}
		data, err = a.syncDevice(r.Context(), token, incoming)
		if errors.Is(err, conflict) {
			fail(w, 409, "云端配置已变更，请重新连接")
			return
		}
		if errors.Is(err, compressionFailed) {
			fail(w, 503, "云端词典压缩未完成。两端词典均已保留，请检查 Codex CLI 和模型后重试。")
			return
		}
	case "POST record":
		if !a.devices[token] {
			fail(w, 403, "请从桌面端重新登录")
			return
		}
		var record Record
		if !load(&record) {
			return
		}
		if record.Validate() != nil || record.Duration < 0 || record.Duration > 300000 || record.Raw == "" || record.Text == "" || len(record.Raw) > 128<<10 || len(record.Text) > 512<<10 || (record.Outcome != "copy" && record.Outcome != "applied") {
			fail(w, 400, "无效的转录记录")
			return
		}
		// Older clients reported a rich-text object as a one-character edit.
		if record.Mode == "edit" && record.Selection == "\uFFFC" {
			record.Mode, record.Selection = "dictate", ""
		}
		err = a.record(record)
		if err == nil && record.Outcome == "applied" && record.Mode == "edit" {
			a.wakeReview()
		}
	default:
		fail(w, 404, "Unknown API")
		return
	}
	if err != nil {
		fail(w, 400, "操作未完成，请检查输入和服务配置")
		return
	}
	write(w, 200, data)
}

// Use a generic public error instead of exposing upstream credentials or private text.
func publicError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "请求超时"
	}
	if errors.Is(err, asr.ErrArrearage) {
		return AccountOverdue
	}
	var status asr.ProviderStatus
	if errors.As(err, &status) {
		switch status {
		case http.StatusPaymentRequired:
			return PaymentRequired
		case http.StatusTooManyRequests:
			return "模型请求过于频繁，请稍后重试（429）"
		case http.StatusUnauthorized, http.StatusForbidden:
			return "模型服务拒绝访问，请检查密钥和权限"
		}
		return "模型服务请求失败（HTTP " + strconv.Itoa(int(status)) + "）"
	}
	var h *http.MaxBytesError
	if errors.As(err, &h) {
		return "请求过大"
	}
	if errors.Is(err, io.EOF) {
		return "服务已断开"
	}
	return "服务请求失败，请检查模型配置和网络"
}
