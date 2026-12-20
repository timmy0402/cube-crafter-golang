package main

import (
	"strings"
	"testing"
)

func TestCheckClean(t *testing.T) {
	var out strings.Builder
	problems, err := check(t.Context(), sampleSource(), &out)
	if err != nil || problems != 0 {
		t.Fatalf("check = %d, %v; want 0 problems\n%s", problems, err, out.String())
	}
	for _, want := range []string{"Coordinated Universal Time", "SolveTimes", "not copied (Build Plan 14.2)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

// TestCheckProblems has one row of every kind copy would refuse.
func TestCheckProblems(t *testing.T) {
	src := sampleSource()
	src.solveTimes = append(src.solveTimes,
		srcSolveTime{TimeID: 20, UserID: nil, SolveTime: "10.00", PuzzleType: "3x3", SolveStatus: new("Completed")},
		srcSolveTime{TimeID: 21, UserID: new(int64(5)), SolveTime: "10.00", PuzzleType: "3x3", SolveStatus: new("dnf")},
		srcSolveTime{TimeID: 22, UserID: new(int64(5)), SolveTime: "1.50", PuzzleType: "3x3", SolveStatus: new("+2")},
		srcSolveTime{TimeID: 23, UserID: new(int64(5)), SolveTime: "10.00", PuzzleType: "THREE", SolveStatus: new("Completed")},
	)
	src.dailyReminders = append(src.dailyReminders,
		srcDailyReminder{ReminderID: 50, UserID: 9, ReminderTime: "9:00", Timezone: "UTC"},
		srcDailyReminder{ReminderID: 51, UserID: 9, ReminderTime: "09:00", Timezone: "Mars/Olympus_Mons"},
	)
	src.commandLogs = append(src.commandLogs,
		srcCommandLog{LogID: 60, CommandName: nil, UseTime: new(day)},
		srcCommandLog{LogID: 61, CommandName: new("time"), UseTime: nil},
	)
	src.commandTracks = append(src.commandTracks,
		srcCommandTrack{CommandName: "time", UsageMonth: "2026-12", UsageCount: 1})

	var out strings.Builder
	problems, err := check(t.Context(), src, &out)
	if err != nil {
		t.Fatal(err)
	}
	if problems != 9 {
		t.Errorf("check found %d problems, want 9\n%s", problems, out.String())
	}
	for _, want := range []string{
		"SolveTimes TimeID 20: UserID is NULL",
		"SolveTimes TimeID 21: solve: unknown penalty",
		"SolveTimes TimeID 22: SolveTime 1.50: negative",
		"SolveTimes TimeID 23: puzzle: unknown puzzle",
		"DailyReminders ReminderID 50: reminder: time must be",
		"DailyReminders ReminderID 51: reminder: unknown IANA time zone",
		"CommandLog LogID 60: CommandName is NULL",
		"CommandLog LogID 61: UseTime is NULL",
		"CommandTrack time 2026-12: month",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

// TestCheckDuplicates checks that a second daily scramble or daily entry is
// listed as skipped, with the row that is kept, and isn't counted as a problem.
func TestCheckDuplicates(t *testing.T) {
	src := sampleSource()
	src.dailyScrambles = append(src.dailyScrambles,
		srcDailyScramble{ScrambleID: 30, ScrambleText: "F", ScrambleDate: day, PuzzleType: "3x3"})
	src.dailySolves = append(src.dailySolves,
		srcDailySolve{SolveID: 40, UserID: new(int64(5)), SolveTime: 11, SolveDate: day, SolveStatus: "Completed"},
		srcDailySolve{SolveID: 41, UserID: new(int64(5)), SolveTime: 12, SolveDate: day, SolveStatus: "DNF"})

	var out strings.Builder
	problems, err := check(t.Context(), src, &out)
	if err != nil || problems != 0 {
		t.Fatalf("check = %d, %v; want 0 problems\n%s", problems, err, out.String())
	}
	for _, want := range []string{
		"skipped: DailyScramble ScrambleID 30: second scramble for 2026-12-08; ScrambleID 2 is kept",
		"skipped: DailySolves SolveID 40: second entry by UserID 5 on 2026-12-08; SolveID 4 is kept",
		"skipped: DailySolves SolveID 41: second entry by UserID 5 on 2026-12-08; SolveID 4 is kept",
		"2 rows, 0 can't be copied, 1 duplicates skipped",
		"3 rows, 0 can't be copied, 2 duplicates skipped",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}
