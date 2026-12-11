package features

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
	"github.com/busconductors/bounty-run-desktop/internal/doctor"
)

const (
	explainFeature = "explain"
	explainPrompt  = "explain-v1"
	explainTokens  = 2048
	// wholeRun is the cache key of a question about the run, not one stage.
	wholeRun = "run"

	// LogTailLines is the most lines of engine.log that are sent.
	LogTailLines = 200
	maxWarns     = 100
	maxStageEnds = 100
	maxLogLine   = 400
	maxEventLine = 64 << 10
)

var stageName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

var explainSchema = json.RawMessage(`{"type":"object","properties":{` +
	`"cause":{"type":"string"},` +
	`"evidence_lines":{"type":"array","items":{"type":"string"},"maxItems":8},` +
	`"fix_steps":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":8},` +
	`"settings_hint":{"type":"string"}},` +
	`"required":["cause","evidence_lines","fix_steps","settings_hint"],"additionalProperties":false}`)

const explainSystem = "You explain to the operator of a security reconnaissance tool why a stage failed, was " +
	"skipped or had its output capped, or why a run found nothing. Use only the data given. Give the most " +
	"likely cause, quote the lines that show it, and give concrete steps to fix it; if the data does not show " +
	"a cause, say so. A stage the operator turned off, or finding nothing on a clean target, is not a fault. " +
	"settings_hint is empty unless one of these settings would help, and then names it: launch.Preset, " +
	"launch.Intensity, launch.Proxy, launch.RateLimit, launch.Threads, launch.Timeout, launch.Retries, " +
	"launch.Wordlist, launch.Resolvers, launch.DNSRate, launch.MaxHosts, launch.NucleiSeverity, " +
	"launch.NucleiC, launch.NucleiTimeout, launch.MaxParamURLs, paths.toolDirs. " + ai.UntrustedNotice

// ExplainInput is the operator data the caller gathers.
type ExplainInput struct {
	LogTail string         // the end of engine.log
	Doctor  *doctor.Report // nil when the tool check failed
}

// Explanation is the model's answer.
type Explanation struct {
	Cause         string   `json:"cause"`
	EvidenceLines []string `json:"evidence_lines"`
	FixSteps      []string `json:"fix_steps"`
	SettingsHint  string   `json:"settings_hint,omitempty"`
}

// ExplainResult is an explanation and whether it came from the sidecar.
type ExplainResult struct {
	Explanation
	Cached bool `json:"cached"`
}

var (
	secretHeader = regexp.MustCompile(`(?i)\b(authorization|proxy-authorization|cookie|set-cookie|x-api-key)\s*:.*`)
	urlUserinfo  = regexp.MustCompile(`://[^/\s'"]+@`)
	urlQuery     = regexp.MustCompile(`(https?://[^\s?#'"]*)[?#][^\s'"]*`)
)

// scrubLine removes what a log line may carry that the model has no use for:
// credentials, URL queries and the operator's home directory.
func scrubLine(s, home string) string {
	s = secretHeader.ReplaceAllString(s, "$1: [redacted]")
	s = urlUserinfo.ReplaceAllString(s, "://")
	s = urlQuery.ReplaceAllString(s, "$1")
	if len(home) > 1 {
		s = strings.ReplaceAll(s, home, "~")
	}
	return clip(s, maxLogLine)
}

// newest joins the last lines that fit in one untrusted block.
func newest(lines []string) string {
	size, from := 0, len(lines)
	for from > 0 && size+len(lines[from-1])+1 <= listCap {
		from--
		size += len(lines[from]) + 1
	}
	return strings.Join(lines[from:], "\n")
}

type runEvent struct {
	Type       string         `json:"type"`
	Level      string         `json:"level"`
	Msg        string         `json:"msg"`
	Stage      string         `json:"stage"`
	Status     string         `json:"status"`
	Reason     string         `json:"reason"`
	DurationMs int64          `json:"duration_ms"`
	Counts     map[string]int `json:"counts"`
}

// readEvents returns the run's stage ends and warning or error logs. Tool
// output and findings are never taken. The stream can be very large, so it is
// read line by line and oversized lines are skipped.
func readEvents(runDir, home string) (stages, warns []string, err error) {
	f, err := os.Open(filepath.Join(runDir, "events.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read events: %w", err)
	}
	defer f.Close()
	keep := func(list []string, s string, n int) []string {
		list = append(list, s)
		if len(list) > n {
			list = list[1:]
		}
		return list
	}
	r := bufio.NewReaderSize(f, maxEventLine)
	long := false
	for {
		line, rerr := r.ReadSlice('\n')
		if errors.Is(rerr, bufio.ErrBufferFull) {
			long = true
			continue
		}
		var ev runEvent
		if !long && json.Unmarshal(line, &ev) == nil {
			switch {
			case ev.Type == "stage_end":
				var counts []string
				for k, v := range ev.Counts {
					counts = append(counts, fmt.Sprintf("%s=%d", k, v))
				}
				slices.Sort(counts)
				s := row(ev.Stage, ev.Status, fmt.Sprintf("%d ms", ev.DurationMs), strings.Join(counts, " "))
				if ev.Reason != "" {
					s += " | " + scrubLine(oneLine(ev.Reason), home)
				}
				stages = keep(stages, s, maxStageEnds)
			case ev.Type == "log" && (ev.Level == "warn" || ev.Level == "error"):
				warns = keep(warns, ev.Level+": "+scrubLine(oneLine(ev.Msg), home), maxWarns)
			}
		}
		long = false
		if rerr == io.EOF {
			return stages, warns, nil
		}
		if rerr != nil {
			return nil, nil, fmt.Errorf("read events: %w", rerr)
		}
	}
}

func explainMessage(runDir, stage string, in ExplainInput) (string, error) {
	home, _ := os.UserHomeDir()
	stages, warns, err := readEvents(runDir, home)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if stage == "" {
		b.WriteString("Explain this run: why did it find nothing, or what went wrong?")
	} else {
		fmt.Fprintf(&b, "Explain stage %q of this run.", stage)
	}
	section := func(title, label string, lines []string) {
		if len(lines) > 0 {
			b.WriteString("\n\n" + title + ":\n" + ai.Untrusted(label, newest(lines)))
		}
	}
	section("Finished stages (stage | status | duration | counts | reason)", "stages", stages)
	section("Warnings and errors", "warnings", warns)
	var tail []string
	if t := strings.TrimRight(in.LogTail, "\n"); t != "" {
		tail = strings.Split(t, "\n")
		tail = tail[max(0, len(tail)-LogTailLines):]
		for i, l := range tail {
			tail[i] = scrubLine(l, home)
		}
	}
	section("End of engine.log", "engine-log", tail)
	if in.Doctor != nil {
		// Names and status only: paths and guidance name local directories.
		tools := []string{fmt.Sprintf("%d tools not ready", in.Doctor.Missing)}
		for _, r := range in.Doctor.Rows {
			if r.Status == doctor.StatusOK || r.Status == doctor.StatusUnavailable {
				continue
			}
			s := r.Name + ": " + r.Status
			if len(r.Affects) > 0 {
				s += " (affects " + strings.Join(r.Affects, ", ") + ")"
			}
			tools = append(tools, clip(oneLine(s), maxField))
		}
		section("Tool check (tools not listed are installed)", "doctor", tools)
	}
	return b.String(), nil
}

func decodeExplanation(raw json.RawMessage, e *Explanation) error {
	*e = Explanation{}
	if err := json.Unmarshal(raw, e); err != nil {
		return err
	}
	if strings.TrimSpace(e.Cause) == "" {
		return errors.New("cause is blank")
	}
	if err := filled("evidence_lines", e.EvidenceLines, 0, 8); err != nil {
		return err
	}
	return filled("fix_steps", e.FixSteps, 1, 8)
}

// Explain says why a stage (or, with stage "", the run) failed or came up
// empty. One answer is kept per run and stage.
func Explain(ctx context.Context, env Env, stage string, in ExplainInput) (ExplainResult, error) {
	var res ExplainResult
	if stage != "" && !stageName.MatchString(stage) {
		return res, fmt.Errorf("invalid stage %q", clip(oneLine(stage), maxField))
	}
	if err := ai.Authorize(env.RunDir, env.Policy, false); err != nil {
		return res, err
	}
	sidecar, err := ai.NewSidecar(env.RunDir, explainFeature)
	if err != nil {
		return res, err
	}
	id := stage
	if id == "" {
		id = wholeRun
	}
	key := ai.CacheKey{PromptVersion: explainPrompt, Model: env.Model, Provider: env.Provider}
	raw, ok, err := sidecar.Get(id, key)
	if err != nil {
		return res, err
	}
	if ok && decodeExplanation(raw, &res.Explanation) == nil {
		res.Cached = true
		return res, nil
	}
	input, err := explainMessage(env.RunDir, stage, in)
	if err != nil {
		return res, err
	}
	raw, err = env.call(ctx, ai.Request{
		System:    explainSystem,
		Messages:  []ai.Message{{Role: "user", Content: input}},
		Schema:    explainSchema,
		MaxTokens: explainTokens,
	}, func(raw json.RawMessage) error { return decodeExplanation(raw, &res.Explanation) })
	if err != nil {
		return res, err
	}
	return res, sidecar.Put(id, key, raw)
}
