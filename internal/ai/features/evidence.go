package features

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/busconductors/bounty-run-desktop/internal/findings"
)

const (
	maxRequest  = 4000
	maxResponse = 6000
	maxRepro    = 4000
	maxNuclei   = 8 << 20 // longest nuclei JSONL line that is read
)

// exchange is the stored evidence of one finding, trimmed.
type exchange struct{ request, response, repro string }

// readExchange reads the first stored evidence of fp. Reads are confined to
// the run directory, whatever the evidence tree links to.
func readExchange(runDir, fp string) exchange {
	var ex exchange
	root, err := os.OpenRoot(runDir)
	if err != nil {
		return ex
	}
	defer root.Close()
	base := filepath.Join("evidence", fp)
	d, err := root.Open(base)
	if err != nil {
		return ex
	}
	names, err := d.Readdirnames(-1)
	d.Close()
	if err != nil {
		return ex
	}
	var numbers []int
	for _, name := range names {
		if n, err := strconv.Atoi(name); err == nil {
			numbers = append(numbers, n)
		}
	}
	slices.Sort(numbers)
	read := func(path string, limit int) string {
		f, err := root.Open(path)
		if err != nil {
			return ""
		}
		defer f.Close()
		b, _ := io.ReadAll(io.LimitReader(f, int64(limit)+1))
		return clip(string(b), limit)
	}
	// Tool findings link artifacts without an exchange, so look past those.
	for _, n := range numbers {
		dir := filepath.Join(base, strconv.Itoa(n))
		if ex.request == "" && ex.response == "" {
			ex.request = read(filepath.Join(dir, "request.http"), maxRequest)
			ex.response = read(filepath.Join(dir, "response.http"), maxResponse)
		}
		if ex.repro == "" {
			ex.repro = reproCommand(read(filepath.Join(dir, "repro.sh"), maxRepro))
		}
	}
	return ex
}

// reproCommand strips the script preamble, as the engine does.
func reproCommand(script string) string {
	var lines []string
	for _, l := range strings.Split(script, "\n") {
		if strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "#!") && strings.TrimSpace(l) != "set -eu" {
			lines = append(lines, l)
		}
	}
	command := strings.TrimSpace(strings.Join(lines, "\n"))
	if strings.Contains(command, "repro withheld") {
		return ""
	}
	return command
}

// shellWords splits a command quoted by the engine (shlex.join).
func shellWords(s string) []string {
	var words []string
	var word strings.Builder
	var quote rune
	started := false
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, started = r, true
		case r == ' ' || r == '\n' || r == '\t':
			if started {
				words = append(words, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteRune(r)
			started = true
		}
	}
	if started {
		words = append(words, word.String())
	}
	return words
}

// bareRepro is the repro without anything that carries a request: for curl the
// method and the bare URL only; another tool's command is scrubbed like a log.
func bareRepro(command string) string {
	words := shellWords(command)
	if len(words) == 0 {
		return ""
	}
	if filepath.Base(words[0]) != "curl" {
		home, _ := os.UserHomeDir()
		first, _, _ := strings.Cut(command, "\n")
		return scrubLine(first, home)
	}
	out := []string{"curl"}
	if i := slices.Index(words, "-X"); i >= 0 && i+1 < len(words) {
		out = append(out, "-X", words[i+1])
	}
	// build_curl puts the URL last.
	if last := words[len(words)-1]; strings.Contains(last, "://") {
		out = append(out, bareURL(last))
	}
	return strings.Join(out, " ")
}

// narrative is what the scanner's template says about a finding.
type narrative struct {
	Description string   `json:"description,omitempty"`
	Impact      string   `json:"impact,omitempty"`
	Remediation string   `json:"remediation,omitempty"`
	References  []string `json:"references,omitempty"`
	CVE         []string `json:"cve,omitempty"`
	CWE         []string `json:"cwe,omitempty"`
	CVSSScore   string   `json:"cvss_score,omitempty"`
	CVSSVector  string   `json:"cvss_vector,omitempty"`
}

// strList accepts what nuclei writes for a list: a string, a list or null.
func strList(v any) []string {
	switch v := v.(type) {
	case string:
		if v != "" {
			return []string{v}
		}
	case []any:
		var out []string
		for _, x := range v {
			if s, ok := x.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// eachLine calls fn for every line of path no longer than maxNuclei.
func eachLine(path string, fn func([]byte)) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64<<10)
	var line []byte
	long := false
	for {
		chunk, err := r.ReadSlice('\n')
		if !long {
			line = append(line, chunk...)
			long = len(line) > maxNuclei
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if !long && len(line) > 0 {
			fn(line)
		}
		line, long = line[:0], false
		if err != nil {
			return
		}
	}
}

// readNarrative collects the template metadata of f from the run's nuclei
// output, then lets the AI narrative overlay fill the same fields the report
// would. The exchange recorded on those lines is never decoded.
func readNarrative(runDir string, f findings.Finding) narrative {
	var n narrative
	paths, _ := filepath.Glob(filepath.Join(runDir, "nuclei*.jsonl"))
	template := []byte(f.Template)
	for _, path := range paths {
		eachLine(path, func(line []byte) {
			if !bytes.Contains(line, template) {
				return
			}
			var j struct {
				Template string `json:"template-id"`
				Host     string `json:"host"`
				Matched  string `json:"matched-at"`
				Info     struct {
					Description    string `json:"description"`
					Reference      any    `json:"reference"`
					Classification struct {
						CVE     any    `json:"cve-id"`
						CWE     any    `json:"cwe-id"`
						Score   any    `json:"cvss-score"`
						Metrics string `json:"cvss-metrics"`
					} `json:"classification"`
				} `json:"info"`
			}
			if json.Unmarshal(line, &j) != nil || j.Template != f.Template || j.Host != f.Host || j.Matched != f.URL {
				return
			}
			c := j.Info.Classification
			n.Description = j.Info.Description
			n.References = strList(j.Info.Reference)
			n.CVE, n.CWE, n.CVSSVector = strList(c.CVE), strList(c.CWE), c.Metrics
			for i, id := range n.CVE {
				n.CVE[i] = strings.ToUpper(id)
			}
			if c.Score != nil {
				b, _ := json.Marshal(c.Score)
				n.CVSSScore = strings.Trim(string(b), `"`)
			}
		})
	}
	var overlay struct {
		V    int `json:"v"`
		ByFP map[string]struct {
			Description string `json:"description"`
			Impact      string `json:"impact"`
			Remediation string `json:"remediation"`
		} `json:"by_fp"`
	}
	b, err := os.ReadFile(filepath.Join(runDir, "ai", "narrative.json"))
	if err == nil && json.Unmarshal(b, &overlay) == nil && overlay.V == 1 {
		o := overlay.ByFP[f.Fingerprint]
		if o.Description != "" {
			n.Description = o.Description
		}
		n.Impact, n.Remediation = o.Impact, o.Remediation
	}
	return n
}
