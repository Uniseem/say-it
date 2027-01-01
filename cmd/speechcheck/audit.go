package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

type totals struct {
	N       int
	Results int
	Passed  int
}

func (c *totals) add(r report) {
	c.N++
	if r.Status == "result" {
		c.Results++
	}
	if r.Failure == "" && r.Status == "result" {
		c.Passed++
	}
}

type auditSummary struct {
	Total                                                                              totals
	UniqueClips, DuplicateClips, NoClip, Recoveries, LocalPreviews                     int
	AudioMillis                                                                        int64
	FirstLocalP50, FirstLocalP95, FirstASRP50, FirstASRP95, AfterStopP50, AfterStopP95 int64
	ByPath, ByVoice, ByFamily, ByDuration, ByEditor                                    map[string]*totals
	Flags                                                                              []string
}

// Earlier journals used only the direct DeepSeek endpoint.
func (r report) editorName() string {
	if r.Editor == "" {
		return "deepseek-flash"
	}
	return r.Editor
}

func group(m map[string]*totals, k string, r report) {
	if m[k] == nil {
		m[k] = &totals{}
	}
	m[k].add(r)
}
func percentile(v []int64, p int) int64 {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return v[(len(v)*p-1)/100]
}
func readReports(reader io.Reader) ([]report, error) {
	rows := []report{}
	seen := map[string]bool{}
	scan := bufio.NewScanner(reader)
	scan.Buffer(nil, 4<<20)
	for scan.Scan() {
		var row report
		if err := json.Unmarshal(scan.Bytes(), &row); err != nil {
			return nil, fmt.Errorf("invalid record %d: %w", len(rows)+1, err)
		}
		if seen[row.ID] || row.ID == "" {
			return nil, fmt.Errorf("duplicate or blank id at record %d", len(rows)+1)
		}
		seen[row.ID] = true
		rows = append(rows, row)
	}
	return rows, scan.Err()
}
func summarize(rows []report) auditSummary {
	summary := auditSummary{ByEditor: map[string]*totals{}, ByVoice: map[string]*totals{}, ByPath: map[string]*totals{}, ByFamily: map[string]*totals{}, ByDuration: map[string]*totals{}}
	hashes := map[string]bool{}
	var local, cloud, tail []int64
	for _, r := range rows {
		if r.Hash == "" {
			summary.NoClip++
		} else if hashes[r.Hash] {
			summary.DuplicateClips++
		} else {
			hashes[r.Hash] = true
		}
		summary.Total.add(r)
		summary.AudioMillis += int64(r.DurationMS)
		if r.Recovered {
			summary.Recoveries++
		}
		if r.Failure != "" {
			summary.Flags = append(summary.Flags, r.ID)
		}
		duration := "under1s"
		switch {
		case r.DurationMS >= 30000:
			duration = "30s+"
		case r.DurationMS >= 10000:
			duration = "10-30s"
		case r.DurationMS >= 5000:
			duration = "5-10s"
		case r.DurationMS >= 1000:
			duration = "1-5s"
		}
		group(summary.ByDuration, duration, r)
		group(summary.ByPath, r.Path, r)
		group(summary.ByEditor, r.editorName(), r)
		group(summary.ByVoice, r.Voice, r)
		family, _, _ := strings.Cut(r.ID, "_")
		if strings.HasPrefix(r.ID, "edit_language_") {
			family = "edit_language"
		}
		group(summary.ByFamily, family, r)
		if r.Local != "" {
			summary.LocalPreviews++
		}
		if r.Path == "live" && r.Status == "result" && !r.Recovered {
			if r.FirstLocal > 0 {
				local = append(local, r.FirstLocal)
			}
			if r.FirstASR > 0 {
				cloud = append(cloud, r.FirstASR)
			}
			tail = append(tail, r.Elapsed-int64(r.DurationMS))
		}
	}
	summary.UniqueClips = len(hashes)
	summary.FirstLocalP50 = percentile(local, 50)
	summary.FirstLocalP95 = percentile(local, 95)
	summary.FirstASRP50 = percentile(cloud, 50)
	summary.FirstASRP95 = percentile(cloud, 95)
	summary.AfterStopP50 = percentile(tail, 50)
	summary.AfterStopP95 = percentile(tail, 95)
	return summary
}
func loadReports(path string) ([]report, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return readReports(f)
}

// The original outcome always wins, including provider and assertion failures.
func addPreviews(primary, extra []report) ([]report, error) {
	seen := map[string]bool{}
	for _, r := range primary {
		seen[r.ID] = true
	}
	for _, r := range extra {
		if r.Path != "local" || r.Text != "" || r.Raw != "" {
			return nil, fmt.Errorf("expected preview-only data for %s", r.ID)
		}
		if !seen[r.ID] {
			primary = append(primary, r)
			seen[r.ID] = true
		}
	}
	return primary, nil
}

func audit(rows []report) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(summarize(rows))
}

// Report corpus-level edit rates by weighting each reference by its own length.
func auditReferences(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	var records, failed, count, local, asr, final int
	seen := map[string]bool{}
	for scanner.Scan() {
		var row struct {
			ID, Hash, Status                           string
			Units, LocalErrors, ASRErrors, FinalErrors int
		}
		if e := json.Unmarshal(scanner.Bytes(), &row); e != nil {
			return e
		}
		if row.Units == 0 || row.Hash == "" || seen[row.Hash] {
			return fmt.Errorf("invalid reference result %s", row.ID)
		}
		seen[row.Hash] = true
		records++
		if row.Status != "result" {
			failed++
		}
		count += row.Units
		local += row.LocalErrors
		asr += row.ASRErrors
		final += row.FinalErrors
	}
	if e := scanner.Err(); e != nil {
		return e
	}
	if count == 0 {
		return fmt.Errorf("no reference data")
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"clips": records, "failed": failed, "units": count, "local": float64(local) / float64(count), "asr": float64(asr) / float64(count), "edited": float64(final) / float64(count)})
}

// Export synthetic examples for review. Keep spreadsheet readers from
// interpreting a transcript or completion as a formula.
func exportCases(reports []report, jobs []job, flagged bool) error {
	refs := map[string]job{}
	for _, j := range jobs {
		refs[j.ID] = j
	}
	fmt.Print("\ufeff")
	w := csv.NewWriter(os.Stdout)
	if err := w.Write([]string{"样本", "路径", "音色", "时长（毫秒）", "合成原文", "原选区", "本地预览", "云端识别", "文字成稿", "程序状态", "需复核", "检查详情", "分段事件数", "发生重传", "输入音频 SHA-256", "整理模型"}); err != nil {
		return err
	}
	for _, r := range reports {
		if flagged && r.Failure == "" {
			continue
		}
		j, ok := refs[r.ID]
		if !ok {
			return fmt.Errorf("unknown fixture %s", r.ID)
		}
		flag := "否"
		if r.Path == "local" {
			flag = "仅本地预览"
		}
		if r.Failure != "" {
			flag = "是"
		}
		columns := []string{r.ID, r.Path, r.Voice, strconv.Itoa(r.DurationMS), j.Text, j.Selection, r.Local, r.Raw, r.Text, r.Status, flag, r.Failure, strconv.Itoa(r.Segments), strconv.FormatBool(r.Recovered), r.Hash, r.editorName()}
		for k, v := range columns {
			if trimmed := strings.TrimSpace(v); len(trimmed) > 0 && strings.ContainsRune("=+-@", rune(trimmed[0])) {
				columns[k] = "'" + v
			}
		}
		if err := w.Write(columns); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}
