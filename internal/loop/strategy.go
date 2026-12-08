// Package loop makes the agent's iteration control a pluggable seam. The
// default strategy is a fixed iteration budget; alternatives can implement
// budget-by-token, early-stop on repeated errors, or any other policy.
package loop

// Strategy controls how long the agent loop runs.
type Strategy interface {
	Name() string
	// MaxIterations is the hard upper bound.
	MaxIterations() int
	// ShouldContinue is consulted after each step. step is 1-based.
	ShouldContinue(step int, consecutiveFailures int) bool
}

// BudgetStrategy is the default standard strategy: a fixed iteration budget
// with an optional early stop after repeated failed steps.
type BudgetStrategy struct {
	maxIterations          int
	maxConsecutiveFailures int // 0 disables the early stop
}

func NewBudget(maxIterations int) *BudgetStrategy {
	if maxIterations < 1 {
		maxIterations = 30
	}
	return &BudgetStrategy{maxIterations: maxIterations}
}

// WithFailureLimit configures an early stop after N consecutive failed steps.
func (s *BudgetStrategy) WithFailureLimit(n int) *BudgetStrategy {
	s.maxConsecutiveFailures = n
	return s
}

func (s *BudgetStrategy) Name() string       { return "budget" }
func (s *BudgetStrategy) MaxIterations() int { return s.maxIterations }

func (s *BudgetStrategy) ShouldContinue(step int, consecutiveFailures int) bool {
	if step >= s.maxIterations {
		return false
	}
	if s.maxConsecutiveFailures > 0 && consecutiveFailures >= s.maxConsecutiveFailures {
		return false
	}
	return true
}

var _ Strategy = (*BudgetStrategy)(nil)
