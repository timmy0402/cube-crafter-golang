package usecase

import "context"

// GetTrainerCase gives a case of an algorithm set to practice, with a scramble
// that leads to it (/train).
type GetTrainerCase struct {
	source TrainerSource
}

// NewGetTrainerCase returns the use case.
func NewGetTrainerCase(source TrainerSource) *GetTrainerCase {
	return &GetTrainerCase{source: source}
}

// Execute returns the case of set (such as "pll") with this ID, or a random one
// if caseID is empty. Its error wraps ErrScramblerUnavailable when the
// Scrambler fails.
func (uc *GetTrainerCase) Execute(ctx context.Context, set, caseID string) (TrainerCase, error) {
	return uc.source.Case(ctx, set, caseID)
}
