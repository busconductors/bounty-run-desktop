package ai

import (
	"errors"
	"fmt"
	"sync"
)

// bytesPerToken is deliberately low so that estimates err on the high side.
const bytesPerToken = 3

// ErrBudgetExceeded matches every BudgetError with errors.Is.
var ErrBudgetExceeded = errors.New("ai: run token budget exceeded")

// BudgetError reports a call refused because it would pass the per-run cap.
type BudgetError struct {
	Cap, Used, Need int
}

func (e *BudgetError) Error() string {
	return fmt.Sprintf("%v: %d used of %d, call needs about %d", ErrBudgetExceeded, e.Used, e.Cap, e.Need)
}

// Is reports whether target is ErrBudgetExceeded.
func (e *BudgetError) Is(target error) bool { return target == ErrBudgetExceeded }

// EstimateTokens bounds the cost of a request before it is sent: the input
// size plus the full output allowance.
func EstimateTokens(req Request) int {
	n := len(req.System) + len(req.Schema)
	for _, m := range req.Messages {
		n += len(m.Content)
	}
	return (n+bytesPerToken-1)/bytesPerToken + maxTokensOr(req.MaxTokens)
}

// Budget tracks the tokens spent on one run against its cap.
type Budget struct {
	mu   sync.Mutex
	cap  int
	used int
}

// NewBudget starts a budget with the tokens already used. A cap of zero or
// less refuses every call.
func NewBudget(cap, used int) *Budget { return &Budget{cap: cap, used: used} }

// Used returns the tokens charged so far, including calls in flight.
func (b *Budget) Used() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used
}

// Reservation is the estimated charge of one call.
type Reservation struct {
	b       *Budget
	need    int
	settled bool
}

// Reserve charges the estimate for req, or returns a *BudgetError.
func (b *Budget) Reserve(req Request) (*Reservation, error) {
	need := EstimateTokens(req)
	b.mu.Lock()
	defer b.mu.Unlock()
	if need > b.cap-b.used {
		return nil, &BudgetError{Cap: b.cap, Used: b.used, Need: need}
	}
	b.used += need
	return &Reservation{b: b, need: need}, nil
}

// Settle replaces the estimate with the reported usage. A zero usage (a
// failed call may still be billed) keeps the estimate charged.
func (r *Reservation) Settle(u Usage) {
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	if r.settled {
		return
	}
	r.settled = true
	if actual := u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens; actual > 0 {
		r.b.used += actual - r.need
	}
}
