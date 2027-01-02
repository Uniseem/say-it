package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/Uniseem/say-it/internal/asr"
	. "github.com/Uniseem/say-it/internal/protocol"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type models struct {
	ASRKey, Region, Workspace, StreamModel, FileModel, StreamURL, FileURL string
	Base, Model, LLMKey                                                   string
}
type store struct{ db *sql.DB }

func open(dir string) (*store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "sayit.sqlite")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	f.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA secure_delete=ON;
 CREATE TABLE IF NOT EXISTS kv(k TEXT PRIMARY KEY,v TEXT);
 CREATE TABLE IF NOT EXISTS versions(rev INTEGER PRIMARY KEY AUTOINCREMENT,body TEXT);
 CREATE TABLE IF NOT EXISTS history(id TEXT PRIMARY KEY,ts INTEGER,body TEXT,eligible INTEGER,reviewed INTEGER DEFAULT 0);
 CREATE INDEX IF NOT EXISTS expiry ON history(ts);`)
	if err != nil {
		return nil, err
	}
	return &store{db}, nil
}
func encode(x any) string { b, _ := json.Marshal(x); return string(b) }
func (s *store) get(k string, dst any) bool {
	var str string
	return s.db.QueryRow("SELECT v FROM kv WHERE k=?", k).Scan(&str) == nil && json.Unmarshal([]byte(str), dst) == nil
}
func (s *store) set(k string, v any) error {
	_, e := s.db.Exec("INSERT OR REPLACE INTO kv VALUES(?,?)", k, encode(v))
	return e
}
func (s *store) models() models {
	m := models{Region: "cn-beijing", Base: "https://api.deepseek.com", Model: "deepseek-flash", StreamModel: asr.DefaultStreamModel, FileModel: asr.DefaultFileModel}
	s.get("models", &m)
	return m
}
func (s *store) settings() Settings {
	v := Settings{Language: "zh-Hans", Retention: 7, Styles: map[string]Style{}, Terms: []Term{}}
	s.get("settings", &v)
	return v
}
func compact(terms []Term) []Term {
	idx := map[string]int{}
	out := []Term{}
	for _, x := range terms {
		x.Word = strings.TrimSpace(x.Word)
		if x.Word == "" {
			continue
		}
		if i, ok := idx[x.Word]; ok {
			out[i].Count += x.Count
			continue
		}
		idx[x.Word] = len(out)
		out = append(out, x)
	}
	if len(out) > 200 {
		slices.SortStableFunc(out, func(a, b Term) int {
			if a.Count != b.Count {
				if a.Count > b.Count {
					return -1
				}
				return 1
			}
			if a.Updated > b.Updated {
				return -1
			}
			if a.Updated < b.Updated {
				return 1
			}
			return strings.Compare(a.Word, b.Word)
		})
		out = out[:200]
	}
	return out
}

var conflict = errors.New("revision conflict")

func (s *store) save(v Settings, review []Record) error { return s.saveWithModels(v, review, nil) }
func (s *store) saveWithModels(v Settings, review []Record, cfg *models) error {
	cur := s.settings()
	if v.Rev != cur.Rev {
		return conflict
	}
	if !slices.Contains([]string{"", "zh-Hans", "zh-Hant", "en", "ru", "uk"}, v.Language) || v.Retention < 1 || v.Retention > 365 || len(v.Preferences) > 32000 || len(v.Terms) > 400 || len(v.Styles) > 60 {
		return errors.New("invalid settings")
	}
	for k, x := range v.Styles {
		if (Presets[k] != "" && k != "文言文") || k == "" || strings.TrimSpace(x.Name) == "" || len(x.Instruction) > 32000 {
			return errors.New("invalid style")
		}
	}
	v.Rev++
	v.Updated = max(cur.Updated+1, time.Now().UnixMilli())
	if v.Styles == nil {
		v.Styles = map[string]Style{}
	}
	if review == nil {
		prev := map[string]Term{}
		for _, t := range cur.Terms {
			prev[t.Word] = t
		}
		for i, x := range v.Terms {
			if len([]rune(x.Word)) > 100 {
				return errors.New("term too long")
			}
			old, ok := prev[x.Word]
			if ok {
				old.Enabled = x.Enabled
				v.Terms[i] = old
			} else {
				v.Terms[i] = Term{Word: x.Word, Enabled: x.Enabled, Origin: "manual", Updated: v.Updated}
			}
		}
	}
	v.Terms = compact(v.Terms)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if cfg != nil {
		if _, err = tx.Exec("INSERT OR REPLACE INTO kv VALUES(?,?)", "models", encode(cfg)); err != nil {
			return err
		}
	}
	for _, r := range review {
		res, e := tx.Exec("UPDATE history SET reviewed=1 WHERE id=? AND reviewed=0 AND eligible=1", r.ID)
		if e != nil {
			return e
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return conflict
		}
	}
	if len(review) == 0 || encode(cur.Terms) != encode(v.Terms) {
		if _, err = tx.Exec("INSERT OR REPLACE INTO kv VALUES('settings',?)", encode(v)); err != nil {
			return err
		}
		if cur.Preferences != v.Preferences || encode(cur.Styles) != encode(v.Styles) {
			copy := v
			copy.Terms = nil
			if _, err = tx.Exec("INSERT INTO versions(body) VALUES(?)", encode(copy)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
func (s *store) purge() {
	s.db.Exec("DELETE FROM history WHERE ts<=?", time.Now().Add(-time.Duration(s.settings().Retention)*24*time.Hour).UnixMilli())
}
func (s *store) record(r Record) error {
	r.Created = time.Now().UnixMilli()
	_, err := s.db.Exec("INSERT OR IGNORE INTO history(id,ts,body,eligible) VALUES(?,?,?,?)", r.ID, r.Created, encode(r), r.Mode == "edit" && r.Outcome == "applied")
	return err
}
func list[T any](s *store, q string) ([]T, error) {
	rows, e := s.db.Query(q)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		var b string
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(b), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
