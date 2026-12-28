package usecase

import (
	"errors"
	"fmt"
	"testing"
)

func TestGetTrainerCase(t *testing.T) {
	src := &fakeTrainerSource{res: TrainerCase{ID: "T", Scramble: Scramble{Text: "R U R'", Image: "iVBOR"}}}
	got, err := NewGetTrainerCase(src).Execute(t.Context(), "pll", "T")
	if err != nil {
		t.Fatal(err)
	}
	if got != src.res {
		t.Errorf("case = %+v, want %+v", got, src.res)
	}
	if src.gotSet != "pll" || src.gotCase != "T" {
		t.Errorf("asked for %q of %q, want T of pll", src.gotCase, src.gotSet)
	}
}

func TestGetTrainerCaseUnavailable(t *testing.T) {
	src := &fakeTrainerSource{err: fmt.Errorf("scrambler: 503: %w", ErrScramblerUnavailable)}
	if _, err := NewGetTrainerCase(src).Execute(t.Context(), "oll", ""); !errors.Is(err, ErrScramblerUnavailable) {
		t.Errorf("err = %v, want ErrScramblerUnavailable", err)
	}
}
