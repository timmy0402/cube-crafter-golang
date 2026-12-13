package usecase

import (
	"errors"
	"testing"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// Deleting the solve that holds the best single lowers the best to the next
// one, and the recompute runs in the same transaction, after EnsureUser.
func TestDeleteSolve(t *testing.T) {
	s := newFakeStore()
	u := s.addUser(500, "old name")
	s.addSolve(u.ID, puzzle.Cube3, 10, solve.PenaltyNone)
	best := s.addSolve(u.ID, puzzle.Cube3, 9, solve.PenaltyNone)
	s.addSolve(u.ID, puzzle.Cube3, 11, solve.PenaltyNone)
	s.stats[statKey{u.ID, puzzle.Cube3}] = solve.PersonalBests{Single: new(secs(9))}
	tx := &fakeTx{store: s}

	err := NewDeleteSolve(tx).Execute(t.Context(), DeleteSolveInput{DiscordID: 500, Username: "cuber", TimeID: best})
	if err != nil {
		t.Fatal(err)
	}
	if tx.count != 1 {
		t.Errorf("%d transactions, want 1", tx.count)
	}
	if len(s.calls) == 0 || s.calls[0] != "EnsureUser" {
		t.Errorf("calls = %v, want EnsureUser first", s.calls)
	}
	if _, ok := s.solves[best]; ok {
		t.Error("the solve is still stored")
	}
	if got := s.stats[statKey{u.ID, puzzle.Cube3}].Single; show(got) != "10s" {
		t.Errorf("best single = %s, want 10s, the best of what is left", show(got))
	}
	if s.users[500].Name != "cuber" {
		t.Errorf("name = %q, want it refreshed to cuber", s.users[500].Name)
	}
}

// Deleting the only solve clears every best.
func TestDeleteSolveLast(t *testing.T) {
	s := newFakeStore()
	u := s.addUser(500, "cuber")
	only := s.addSolve(u.ID, puzzle.Cube3, 10, solve.PenaltyNone)
	s.stats[statKey{u.ID, puzzle.Cube3}] = solve.PersonalBests{Single: new(secs(10))}

	err := NewDeleteSolve(&fakeTx{store: s}).Execute(t.Context(), DeleteSolveInput{DiscordID: 500, Username: "cuber", TimeID: only})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := s.stats[statKey{u.ID, puzzle.Cube3}]; !ok || got != (solve.PersonalBests{}) {
		t.Errorf("bests = %+v (stored %v), want a row with every best nil", got, ok)
	}
}

func TestDeleteSolveRefused(t *testing.T) {
	tests := []struct {
		name    string
		timeID  func(s *fakeStore) int64
		wantErr error
	}{
		{
			name:    "no such solve",
			timeID:  func(*fakeStore) int64 { return 999 },
			wantErr: ErrSolveNotFound,
		},
		{
			name: "someone else's solve",
			timeID: func(s *fakeStore) int64 {
				other := s.addUser(600, "other")
				return s.addSolve(other.ID, puzzle.Cube3, 8, solve.PenaltyNone)
			},
			wantErr: ErrNotYourSolve,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeStore()
			timeID := tt.timeID(s)
			solvesBefore := len(s.solves)
			tx := &fakeTx{store: s}

			err := NewDeleteSolve(tx).Execute(t.Context(), DeleteSolveInput{DiscordID: 500, Username: "cuber", TimeID: timeID})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if len(s.solves) != solvesBefore || len(s.stats) != 0 {
				t.Errorf("%d solves and %d stats rows, want %d and 0: nothing written", len(s.solves), len(s.stats), solvesBefore)
			}
			// The refusal rolls back the whole transaction, the user row that
			// EnsureUser created included.
			if _, ok := s.users[500]; ok {
				t.Error("user 500 was created, want it rolled back")
			}
			if tx.count != 1 {
				t.Errorf("%d transactions, want 1", tx.count)
			}
		})
	}
}
