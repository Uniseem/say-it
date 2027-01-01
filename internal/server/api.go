package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/Uniseem/say-it/internal/asr"
	. "github.com/Uniseem/say-it/internal/protocol"
	"golang.org/x/crypto/bcrypt"
	"io"
	"net/http"
	"net/url"
	"regexp"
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
	pending     map[string]Record
	active      map[string]context.CancelFunc
	snapshots   map[string]Settings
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
	a := &API{wake: make(chan struct{}, 1), store: db, tokens: map[string]time.Time{}, pending: map[string]Record{}, active: map[string]context.CancelFunc{}, snapshots: map[string]Settings{}, handler: assets}
	return a, nil
}
func (a *API) Close()                             { a.db.Close() }
func write(w http.ResponseWriter, n int, v any)   { w.WriteHeader(n); json.NewEncoder(w).Encode(v) }
func fail(w http.ResponseWriter, n int, s string) { write(w, n, M{"error": s}) }
func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Password string
		Setup    bool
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
	if !a.get("password", &hash) {
		if !b.Setup || len(b.Password) < 8 {
			fail(w, 400, "请在 Web 后台设置至少 8 字节的密码")
			return
		}
		h, e := bcrypt.GenerateFromPassword([]byte(b.Password), 12)
		if e != nil || a.set("password", string(h)) != nil {
			fail(w, 500, "无法初始化")
			return
		}
	} else if b.Setup || bcrypt.CompareHashAndPassword([]byte(hash), []byte(b.Password)) != nil {
		a.failures = append(a.failures, now)
		fail(w, 401, "密码错误或已初始化")
		return
	}
	token := make([]byte, 32)
	rand.Read(token)
	s := hex.EncodeToString(token)
	a.tokens[s] = now.Add(30 * 24 * time.Hour)
	write(w, 200, M{"token": s})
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
		var s string
		write(w, 200, M{"setup": !a.get("password", &s)})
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
	if op == "speech" {
		unlock()
		a.speech(w, r)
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
	case "POST revoke":
		a.tokens = map[string]time.Time{token: a.tokens[token]}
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
		data = M{"Region": c.Region, "Workspace": c.Workspace, "Base": c.Base, "Model": c.Model, "HasASR": c.ASRKey != "", "HasLLM": c.LLMKey != "", "Agent": a.agentStatus}
	case "POST models", "POST check":
		var v models
		if !load(&v) {
			return
		}
		old := a.models()
		if v.ASRKey == "" {
			v.ASRKey = old.ASRKey
		}
		if v.LLMKey == "" && v.Base == old.Base {
			v.LLMKey = old.LLMKey
		}
		u, e := url.Parse(v.Base)
		if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && u.Scheme != "http" || !regexp.MustCompile("^[A-Za-z0-9-]{0,64}$").MatchString(v.Workspace) || (v.Region != "cn-beijing" && v.Region != "ap-southeast-1") || v.Model == "" || v.ASRKey == "" {
			fail(w, 400, "请核对百炼密钥、地域、工作空间和 LLM 地址")
			return
		}
		if op == "models" {
			err = a.set("models", v)
		} else {
			unlock()
			ctx, stop := context.WithTimeout(r.Context(), 30*time.Second)
			defer stop()
			q := asr.New(asr.Config{Key: v.ASRKey, Region: v.Region, Workspace: v.Workspace})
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
	case "POST cancel", "POST confirm":
		var v struct{ ID, Outcome string }
		if !load(&v) {
			return
		}
		if op == "cancel" {
			if stop := a.active[v.ID]; stop != nil {
				stop()
			}
		} else if rec, ok := a.pending[v.ID]; ok {
			if v.Outcome != "applied" && v.Outcome != "copy" {
				fail(w, 400, "Invalid outcome")
				return
			}
			err = a.record(recWithOutcome(rec, v.Outcome))
			if err == nil && v.Outcome == "applied" && rec.Mode == "edit" {
				a.wakeReview()
			}
		}
		delete(a.pending, v.ID)
		delete(a.snapshots, v.ID)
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
func recWithOutcome(r Record, o string) Record { r.Outcome = o; return r }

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
