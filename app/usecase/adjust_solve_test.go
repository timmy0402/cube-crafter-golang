package usecase

import (
	"errors"
	"testing"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

func TestAdjustSolve(t *testing.T) {
	tests := []struct {
		name        string
		penalty     solve.Penalty // the solve's penalty before
		op          AdjustOp
		wantPenalty solve.Penalty // after
		wantSingle  string        // the best single after: the other solve is 11s
	}{
		// 10s with a +2 counts as 12s, so the 11s solve becomes the best.
		{"+2 on a finished solve", solve.PenaltyNone, AdjustPlus2, solve.PenaltyPlus2, "11s"},
		{"DNF on a finished solve", solve.PenaltyNone, AdjustDNF, solve.PenaltyDNF, "11s"},
		// The DNF replaces the +2 and keeps the stopped time.
		{"DNF on a +2", solve.PenaltyPlus2, AdjustDNF, solve.PenaltyDNF, "11s"},
		// Already a DNF: it stays one, and the command still succeeds.
		{"DNF on a DNF", solve.PenaltyDNF, AdjustDNF, solve.PenaltyDNF, "11s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeStore()
			u := s.addUser(500, "cuber")
			s.addSolve(u.ID, puzzle.Cube3, 11, solve.PenaltyNone)
			id := s.addSolve(u.ID, puzzle.Cube3, 10, tt.penalty)
			tx := &fakeTx{store: s}

			got, err := NewAdjustSolve(tx).Execute(t.Context(), AdjustSolveInput{DiscordID: 500, Username: "cuber", TimeID: id, Op: tt.op})
			if err != nil {
				t.Fatal(err)
			}
			if got.Before.Penalty != tt.penalty || got.After.Penalty != tt.wantPenalty {
				t.Errorf("penalty %v → %v, want %v → %v", got.Before.Penalty, got.After.Penalty, tt.penalty, tt.wantPenalty)
			}
			if got.Before.Raw != secs(10) || got.After.Raw != secs(10) {
				t.Errorf("raw %v → %v, want 10s kept: a penalty never changes the stopped time", got.Before.Raw, got.After.Raw)
			}
			if stored := s.solves[id].attempt; stored.Penalty != tt.wantPenalty || stored.Raw != secs(10) {
				t.Errorf("stored = %v %v, want %v 10s", stored.Raw, stored.Penalty, tt.wantPenalty)
			}
			if single := s.stats[statKey{u.ID, puzzle.Cube3}].Single; show(single) != tt.wantSingle {
				t.Errorf("best single = %s, want %s", show(single), tt.wantSingle)
			}
			if tx.count != 1 || len(s.calls) == 0 || s.calls[0] != "EnsureUser" {
				t.Errorf("%d transactions, calls %v; want 1, EnsureUser first", tx.count, s.calls)
			}
		})
	}
}

func TestAdjustSolveRefused(t *testing.T) {
	tests := []struct {
		name    string
		penalty solve.Penalty // of the user's own solve
		op      AdjustOp
		timeID  func(own, other int64) int64
		wantErr error
	}{
		{"a second +2", solve.PenaltyPlus2, AdjustPlus2, func(own, _ int64) int64 { return own }, solve.ErrAlreadyPlus2},
		{"+2 on a DNF", solve.PenaltyDNF, AdjustPlus2, func(own, _ int64) int64 { return own }, solve.ErrPlus2OnDNF},
		{"no such solve", solve.PenaltyNone, AdjustDNF, func(int64, int64) int64 { return 999 }, ErrSolveNotFound},
		{"someone else's solve", solve.PenaltyNone, AdjustDNF, func(_, other int64) int64 { return other }, ErrNotYourSolve},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeStore()
			u := s.addUser(500, "cuber")
			own := s.addSolve(u.ID, puzzle.Cube3, 10, tt.penalty)
			other := s.addSolve(s.addUser(600, "other").ID, puzzle.Cube3, 9, solve.PenaltyNone)
			before := s.solves[own].attempt

			_, err := NewAdjustSolve(&fakeTx{store: s}).Execute(t.Context(), AdjustSolveInput{DiscordID: 500, Username: "cuber", TimeID: tt.timeID(own, other), Op: tt.op})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if s.solves[own].attempt != before || s.solves[other].attempt.Penalty != solve.PenaltyNone || len(s.stats) != 0 {
				t.Error("a solve or a best was written, want nothing")
			}
		})
	}
}

func TestAdjustSolveUnknownOp(t *testing.T) {
	s := newFakeStore()
	u := s.addUser(500, "cuber")
	id := s.addSolve(u.ID, puzzle.Cube3, 10, solve.PenaltyNone)
	_, err := NewAdjustSolve(&fakeTx{store: s}).Execute(t.Context(), AdjustSolveInput{DiscordID: 500, TimeID: id, Op: 0})
	if err == nil {
		t.Fatal("err = nil, want an error for an unknown adjustment")
	}
	if s.solves[id].attempt.Penalty != solve.PenaltyNone {
		t.Error("the solve was changed")
	}
}
