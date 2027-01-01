package protocol

import (
	"errors"
	"github.com/rivo/uniseg"
	"net/url"
	"strconv"
	"strings"
)

type Style struct{ Name, Instruction string }
type Term struct {
	Word    string
	Enabled bool
	Origin  string
	Count   int
	Updated int64
}
type Settings struct {
	Language, Preferences string
	Retention             int
	Styles                map[string]Style
	Terms                 []Term
	Rev, Updated          int64
	Device                string
}

var Presets = map[string]string{"自然": "Retain word choice, intent, uncertainty and tone. Remove only meaningless fillers and accidental repetitions.", "正式": "Use professional written language without changing certainty.", "简洁": "Remove redundancy and preserve every essential detail.", "结构化": "Organize ideas into paragraphs or lists. Add no claims."}

type Start struct {
	ID, Mode, Selection, Style, Format string
	File                               bool
}

func (s Start) Validate() error {
	if s.ID == "" || len(s.ID) > 80 || (s.Mode != "dictate" && s.Mode != "edit") || (s.Mode == "edit") != (s.Selection != "") || uniseg.GraphemeClusterCount(s.Selection) > 2000 || (s.Format != "纯文本" && s.Format != "Markdown") {
		return errors.New("invalid session or selection")
	}
	return nil
}

const (
	AccountOverdue  = "模型服务已欠费，请核对账户余额"
	PaymentRequired = "模型服务余额或额度不足（402）"
)

type Event struct {
	Kind, Text string
	Source     string `json:",omitempty"`
}
type Record struct {
	Start
	Raw, Text, Outcome     string
	Duration, Created, Rev int64
}

func Address(input string) (string, error) {
	s := strings.ReplaceAll(strings.TrimSpace(input), "：", ":")
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, e := url.Parse(s)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("invalid server address")
	}
	if strings.HasSuffix(u.Host, ":") || u.ForceQuery || u.RawPath != "" {
		return "", errors.New("invalid address suffix")
	}
	if u.Port() != "" {
		port, e := strconv.Atoi(u.Port())
		if e != nil || port < 1 || port > 65535 {
			return "", errors.New("invalid port")
		}
	}
	for _, part := range strings.Split(u.Path, "/") {
		if part == ".." || part == "." {
			return "", errors.New("invalid path")
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}
