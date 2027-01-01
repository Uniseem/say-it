// Command speechcheck sends generated speech through the built desktop and
// standalone server. Only synthetic text, timings and audio digests are saved.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Uniseem/say-it/internal/asr"
	. "github.com/Uniseem/say-it/internal/protocol"
)

type report struct {
	ID, Voice, Path, Hash string
	Editor                string `json:",omitempty"`
	DurationMS            int
	Failure               string
	ReplayResult
}

func main() {
	var bins executables
	flag.StringVar(&bins.server, "server", "build/say-it-server", "server executable")
	flag.StringVar(&bins.desktop, "desktop", "build/Say It.app/Contents/MacOS/sayit", "desktop executable")
	flag.StringVar(&bins.voice, "voice", "build/say-it-voice", "local voice executable")
	flag.BoolVar(&bins.bailian, "bailian", false, "use Model Studio for DeepSeek V4.1 Flash 1214")
	workers := flag.Int("workers", 4, "number of independent server and desktop pairs")
	path := flag.String("out", "", "append-only JSONL results, restart with the same path to resume")
	match := flag.String("match", ".*", "case ID expression")
	padding := flag.Int("tail-ms", 0, "extra trailing silence for speech and challenge cases (0–5000 ms)")
	count := flag.Int("limit", 0, "maximum number of new cases")
	suite := flag.String("suite", "speech", "speech, local, challenges, revisions, agent, evidence, boundaries, short, maximum, fleurs-zh or fleurs-en")
	supplement := flag.String("supplement", "", "add missing script IDs from a local preview journal when auditing speech")
	auditPath := flag.String("audit", "", "summarize an existing speech journal without network access")
	csvMode := flag.Bool("csv", false, "export a speech or challenge journal with the matching synthetic scripts")
	flagged := flag.Bool("flagged", false, "only export cases that failed a check")
	flag.Parse()
	bins.local = *suite == "local"
	if *auditPath != "" {
		if *suite == "fleurs-en" || *suite == "fleurs-zh" {
			if e := auditReferences(*auditPath); e != nil {
				log.Fatal(e)
			}
			return
		}
		rows, e := loadReports(*auditPath)
		if e != nil {
			log.Fatal(e)
		}
		if *supplement != "" {
			if *suite != "speech" {
				log.Fatal("supplement requires the speech suite")
			}
			extra, e := loadReports(*supplement)
			if e != nil {
				log.Fatal(e)
			}
			rows, e = addPreviews(rows, extra)
			if e != nil {
				log.Fatal(e)
			}
		}
		if *csvMode {
			jobs := volume()
			if *suite == "challenges" {
				jobs = challenges()
			} else if *suite != "speech" && !bins.local {
				log.Fatal("CSV requires speech, local or challenges")
			}
			if e := exportCases(rows, jobs, *flagged); e != nil {
				log.Fatal(e)
			}
			return
		}
		if e := audit(rows); e != nil {
			log.Fatal(e)
		}
		return
	}
	if *supplement != "" || *csvMode || *flagged {
		log.Fatal("use -audit to inspect existing results")
	}
	cases := volume()
	if *suite == "challenges" {
		cases = challenges()
	}
	only := regexp.MustCompile(*match)
	seenID := map[string]bool{}
	scripts := map[string]bool{}
	for _, j := range cases {
		if (*suite == "speech" && scripts[j.Text]) || seenID[j.ID] {
			log.Fatal("duplicate script or id ", j.ID)
		}
		scripts[j.Text] = true
		seenID[j.ID] = true
	}
	if *path == "" {
		if bins.local {
			log.Printf("%d local cases; supply -out to run", len(cases))
		} else if *suite == "speech" || *suite == "challenges" {
			log.Printf("%d cases; supply -out to run metered tests", len(cases))
		} else {
			log.Print("supply -out to run metered tests")
		}
		return
	}
	if *workers < 1 || *workers > 12 || !bins.local && (os.Getenv("SAYIT_LIVE_KEY") == "" || (!bins.bailian && os.Getenv("SAYIT_DEEPSEEK_KEY") == "")) {
		log.Fatal("supply live keys for the selected providers and 1-12 workers")
	}
	f, e := os.OpenFile(*path, os.O_RDWR|os.O_APPEND|os.O_CREATE, 0600)
	if e != nil {
		log.Fatal(e)
	}
	defer f.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	speechClock = tick.C
	if !bins.local && *suite != "speech" && *suite != "challenges" {
		if info, e := f.Stat(); e != nil || info.Size() != 0 {
			log.Fatal("use a new journal for the selected suite")
		}
		switch *suite {
		case "fleurs-zh", "fleurs-en":
			e = fleurs(ctx, bins, json.NewEncoder(f), *count, *suite == "fleurs-en")
		case "revisions":
			e = revisionChecks(ctx, bins, json.NewEncoder(f), only)
		case "short":
			e = shortChecks(ctx, bins, json.NewEncoder(f), only)
		case "evidence":
			e = evidenceChecks(ctx, bins, json.NewEncoder(f))
		case "agent":
			e = agentChecks(ctx, bins, json.NewEncoder(f))
		case "boundaries", "maximum":
			e = runConditions(ctx, bins, json.NewEncoder(f), only, *suite == "maximum")
		default:
			log.Fatal("unknown suite")
		}
		if e != nil {
			log.Fatal(e)
		}
		log.Print(*suite, " passed")
		return
	}
	complete := map[string]bool{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(nil, 4<<20)
	for scanner.Scan() {
		var r report
		if e := json.Unmarshal(scanner.Bytes(), &r); e != nil {
			log.Fatal("invalid journal")
		}
		if (r.Path == "local") != bins.local {
			log.Fatal("use separate local and cloud journals")
		}
		complete[r.ID] = true
	}
	if e := scanner.Err(); e != nil {
		log.Fatal(e)
	}
	if *padding < 0 || *padding > 5000 {
		log.Fatal("invalid padding")
	}
	tasks := make(chan job, len(cases))
	for _, j := range cases {
		if complete[j.ID] || !only.MatchString(j.ID) {
			continue
		}
		j.Tail += *padding
		tasks <- j
		if *count > 0 && len(tasks) >= *count {
			break
		}
	}
	close(tasks)
	total := len(tasks)
	log.Printf("queued %d cases using %d lanes", total, *workers)
	if total == 0 {
		return
	}
	var wg sync.WaitGroup
	results := make(chan report, *workers)
	for range min(total, *workers) {
		wg.Go(func() {
			l, err := launch(ctx, bins)
			if err != nil {
				log.Printf("startup failed: %v", err)
				cancel()
				return
			}
			defer l.close()
			for j := range tasks {
				if ctx.Err() != nil {
					return
				}
				result := report{ID: j.ID, Voice: j.Voice, Path: "file", Editor: "deepseek-flash"}
				if bins.bailian {
					result.Editor = studioEditor
				}
				if j.Live {
					result.Path = "live"
				}
				if bins.local {
					result.Path = "local"
					result.Editor = "TinyASR"
					j.Voice = nativeVoice(j)
					result.Voice = j.Voice
					j.Live = false
				}
				pcm, e := l.audio(j)
				if e != nil {
					result.Failure = "synthesis: " + e.Error()
					if errors.Is(e, asr.ErrArrearage) || errors.Is(e, asr.ProviderStatus(402)) {
						result.Error = PaymentRequired
					}
				} else {
					result.DurationMS = len(pcm) / 32
					result.Hash = fmt.Sprintf("%x", sha256.Sum256(pcm))
					for try := 0; try < 2; try++ {
						result.ReplayResult, e = l.run(j, pcm)
						if billingError(result.Error) || e == nil && result.Status != "retry" && result.Status != "error" {
							break
						}
						if ctx.Err() != nil {
							return
						}
						if try == 0 {
							time.Sleep(2 * time.Second)
						}
					}
					if billingError(result.Error) {
						result.Failure = result.Error
					} else if e != nil {
						result.Failure = "transport: " + e.Error()
					} else if bins.local && result.Status == "preview" {
						if strings.TrimSpace(result.Local) == "" {
							result.Failure = "empty local preview"
						}
					} else if result.Status != "result" {
						result.Failure = result.Status + " " + result.Error
					} else {
						result.Failure = j.check(result.Text)
					}
				}
				if ctx.Err() != nil {
					return
				}
				results <- result
			}
		})
	}
	go func() { wg.Wait(); close(results) }()
	enc := json.NewEncoder(f)
	done, bad, failures := 0, 0, 0
	for r := range results {
		if e := enc.Encode(r); e != nil {
			cancel()
			log.Print(e)
			continue
		}
		done++
		if r.Failure != "" {
			bad++
		}
		if r.Status == "" || r.Status == "error" || r.Status == "retry" || strings.HasPrefix(r.Failure, "transport:") {
			failures++
		} else {
			failures = 0
		}
		if billingError(r.Error) {
			log.Print("paused after provider payment error")
			cancel()
		}
		if failures >= 12 {
			log.Print("paused after consecutive provider or program errors")
			cancel()
		}
		if done%100 == 0 || done == total {
			log.Printf("%d/%d complete, %d flagged", done, total, bad)
			f.Sync()
		}
	}
	if done != total {
		os.Exit(2)
	}
}

func billingError(message string) bool {
	return message == AccountOverdue || message == PaymentRequired
}

func nativeVoice(j job) string {
	if j.english() {
		return "Samantha"
	}
	if j.Voice == "Meijia" {
		return j.Voice
	}
	return "Tingting"
}
