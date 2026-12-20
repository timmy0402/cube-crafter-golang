package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/puzzle"
)

func generateDaily(s ChallengeRepo, src ScrambleSource) *GenerateDailyScramble {
	return NewGenerateDailyScramble(s, src, fixedClock(eveningInPacific))
}

// Today's challenge already stored: nothing is asked of the Scrambler.
func TestGenerateDailyExists(t *testing.T) {
	s := dailyStore()
	src := &fakeScrambleSource{}

	res, err := generateDaily(s, src).Execute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res != (GenerateDailyResult{Date: dailyToday}) {
		t.Fatalf("result = %+v, want today's date, not created", res)
	}
	if src.calls != 0 {
		t.Fatalf("Scrambler called %d times, want 0", src.calls)
	}
	if s.dailies[dailyToday] != todaysDaily {
		t.Fatalf("today's challenge = %+v, want it unchanged", s.dailies[dailyToday])
	}
}

// No challenge today: a 3x3 scramble is stored for today's UTC date, which at
// 20:00 in UTC-8 is already the next day.
func TestGenerateDailyCreates(t *testing.T) {
	s := newFakeStore()
	s.dailies[dailyYesterday] = challenge.Daily{Date: dailyYesterday, Puzzle: puzzle.Cube3, Scramble: "F2 B2"}
	src := &fakeScrambleSource{scramble: Scramble{Text: "R U R' U'", Image: "iVBOR-new"}}

	res, err := generateDaily(s, src).Execute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res != (GenerateDailyResult{Date: dailyToday, Created: true}) {
		t.Fatalf("result = %+v, want today's date, created", res)
	}
	if src.puzzle != puzzle.Cube3 {
		t.Fatalf("Scrambler asked for %v, want 3x3", src.puzzle)
	}
	want := challenge.Daily{Date: dailyToday, Puzzle: puzzle.Cube3, Scramble: "R U R' U'", Image: "iVBOR-new"}
	if s.dailies[dailyToday] != want {
		t.Fatalf("stored %+v, want %+v", s.dailies[dailyToday], want)
	}
	if want := []string{"GetDailyScramble", "InsertDailyScramble"}; !slices.Equal(s.calls, want) {
		t.Fatalf("calls = %v, want %v", s.calls, want)
	}
}

// racingStore reads no challenge for today, as if another writer stored it
// just after the read.
type racingStore struct{ *fakeStore }

func (racingStore) GetDailyScramble(context.Context, civil.Date) (challenge.Daily, bool, error) {
	return challenge.Daily{}, false, nil
}

// The insert finds today's already there: not created, and the stored one is
// kept.
func TestGenerateDailyInsertLost(t *testing.T) {
	s := dailyStore()
	src := &fakeScrambleSource{scramble: Scramble{Text: "D2", Image: "iVBOR-late"}}

	res, err := generateDaily(racingStore{s}, src).Execute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Created {
		t.Fatal("Created = true, want false: the insert found today's challenge")
	}
	if s.dailies[dailyToday] != todaysDaily {
		t.Fatalf("today's challenge = %+v, want the first one kept", s.dailies[dailyToday])
	}
}

func TestGenerateDailyScramblerFails(t *testing.T) {
	s := newFakeStore()
	src := &fakeScrambleSource{err: fmt.Errorf("fake: %w", ErrScramblerUnavailable)}

	_, err := generateDaily(s, src).Execute(t.Context())
	if !errors.Is(err, ErrScramblerUnavailable) {
		t.Fatalf("error = %v, want ErrScramblerUnavailable", err)
	}
	if len(s.dailies) != 0 {
		t.Fatalf("stored %v, want nothing", s.dailies)
	}
}
