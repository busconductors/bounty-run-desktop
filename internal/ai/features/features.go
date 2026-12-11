// Package features builds the model requests of the AI features from a run's
// files, and checks and stores the answers. Every feature is consented per run,
// charged to the run's token budget and advisory: it only writes a sidecar
// under <run>/ai. It never imports Wails.
package features

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/busconductors/bounty-run-desktop/internal/ai"
)

const callTimeout = 3 * time.Minute

// ErrBadAnswer means the model replied outside the requested format.
var ErrBadAnswer = errors.New("ai: the model did not answer in the requested format; try again")

// Env is what a feature needs to know about the run and the saved settings.
type Env struct {
	RunDir    string
	Policy    ai.Policy
	Provider  string
	Model     string
	CapTokens int
	// Client builds the provider. It is only called when a request is made,
	// so a cached result needs neither a key nor a network.
	Client func() (ai.Provider, error)
}

// call makes one budgeted request and returns the answer decode accepts.
func (e Env) call(ctx context.Context, req ai.Request, decode func(json.RawMessage) error) (json.RawMessage, error) {
	req.Model = e.Model
	provider, err := e.Client()
	if err != nil {
		return nil, err
	}
	reservation, err := ai.ReserveRun(e.RunDir, e.CapTokens, req)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	raw, usage, err := provider.Complete(ctx, req)
	if serr := reservation.Settle(usage); err == nil {
		err = serr
	}
	if errors.Is(err, ai.ErrBadOutput) {
		return nil, fmt.Errorf("%w (%v)", ErrBadAnswer, err)
	}
	if err != nil {
		return nil, err
	}
	if err := decode(raw); err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrBadAnswer, err)
	}
	return raw, nil
}

// filled checks that list has between lo and hi entries, none blank.
func filled(name string, list []string, lo, hi int) error {
	if len(list) < lo || len(list) > hi {
		return fmt.Errorf("%s has %d entries, want %d to %d", name, len(list), lo, hi)
	}
	for _, s := range list {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s has a blank entry", name)
		}
	}
	return nil
}

// clip cuts s to at most n bytes on a rune boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// oneLine keeps a value from forging further rows.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// bareURL drops credentials, query and fragment, which can carry secrets.
func bareURL(s string) string {
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	if u, err := url.Parse(s); err == nil && u.User != nil {
		u.User = nil
		return u.String()
	}
	return s
}
