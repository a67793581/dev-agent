package loop

import "testing"

func TestBudgetStrategyHonorsBudgetAndFailureLimit(t *testing.T) {
	s := NewBudget(3)
	if s.MaxIterations() != 3 {
		t.Fatalf("MaxIterations = %d, want 3", s.MaxIterations())
	}
	if !s.ShouldContinue(1, 0) || !s.ShouldContinue(2, 0) {
		t.Fatal("should continue within budget")
	}
	if s.ShouldContinue(3, 0) {
		t.Fatal("must stop at the iteration budget")
	}

	limited := NewBudget(30).WithFailureLimit(2)
	if !limited.ShouldContinue(1, 1) {
		t.Fatal("one failure is within limit")
	}
	if limited.ShouldContinue(5, 2) {
		t.Fatal("must stop after consecutive failures reach the limit")
	}
}

func TestBudgetStrategyDefaults(t *testing.T) {
	s := NewBudget(0)
	if s.MaxIterations() != 30 {
		t.Fatalf("default budget = %d, want 30", s.MaxIterations())
	}
	if s.Name() != "budget" {
		t.Fatalf("Name = %s", s.Name())
	}
}
