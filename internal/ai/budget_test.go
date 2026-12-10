package ai

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func budgetReq(chars, maxTokens int) Request {
	return Request{Messages: []Message{{Role: "user", Content: strings.Repeat("a", chars)}}, MaxTokens: maxTokens}
}

func TestEstimateTokens(t *testing.T) {
	req := Request{
		System:    strings.Repeat("s", 300),
		Messages:  []Message{{Role: "user", Content: strings.Repeat("m", 300)}},
		Schema:    json.RawMessage(strings.Repeat("x", 300)),
		MaxTokens: 50,
	}
	if got := EstimateTokens(req); got != 350 {
		t.Fatalf("estimate = %d", got)
	}
	if got := EstimateTokens(budgetReq(1, 0)); got != 1+defaultMaxTokens {
		t.Fatalf("default max tokens: %d", got)
	}
}

func TestBudgetRefusesOverCap(t *testing.T) {
	b := NewBudget(1000, 0)
	_, err := b.Reserve(budgetReq(3000, 100)) // 1000 + 100
	var over *BudgetError
	if !errors.As(err, &over) || !errors.Is(err, ErrBudgetExceeded) {
		t.Fatalf("err = %v", err)
	}
	if over.Cap != 1000 || over.Used != 0 || over.Need != 1100 {
		t.Fatalf("detail = %+v", over)
	}
	if b.Used() != 0 {
		t.Fatal("refused call was charged")
	}
}

func TestBudgetReservesThenSettles(t *testing.T) {
	b := NewBudget(1000, 0)
	r, err := b.Reserve(budgetReq(1500, 100)) // 600
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Reserve(budgetReq(1500, 100)); err == nil {
		t.Fatal("in-flight reservation not counted")
	}
	r.Settle(Usage{InputTokens: 100, OutputTokens: 20, CacheReadTokens: 5, CacheWriteTokens: 5})
	r.Settle(Usage{InputTokens: 999}) // settling twice is a no-op
	if b.Used() != 130 {
		t.Fatalf("used = %d", b.Used())
	}
}

func TestBudgetKeepsEstimateWhenUsageUnknown(t *testing.T) {
	b := NewBudget(1000, 0)
	r, _ := b.Reserve(budgetReq(300, 100))
	r.Settle(Usage{})
	if b.Used() != 200 {
		t.Fatalf("used = %d", b.Used())
	}
}

func TestBudgetPriorUsageAndZeroCap(t *testing.T) {
	if _, err := NewBudget(1000, 999).Reserve(budgetReq(3, 10)); err == nil {
		t.Fatal("prior usage ignored")
	}
	if _, err := NewBudget(0, 0).Reserve(budgetReq(3, 10)); err == nil {
		t.Fatal("zero cap must refuse")
	}
}
