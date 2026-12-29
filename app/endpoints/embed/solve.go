package embed

import (
	"fmt"
	"strings"
	"time"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/level"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// Replies of the solve commands that only the user who used the command sees.
const (
	NoSolvesYet       = "You haven't recorded any solves yet!"
	TimeIDNotFound    = "Time ID not found."
	NotYourTime       = "You cannot delete someone else's time!"
	TimeNotAccessible = "Time not found or inaccessible."
	AlreadyPlus2      = "This solve already has a +2."
	Plus2OnDNF        = "This solve is a DNF, so a +2 can't be added to it."
)

// NoSolveHistory answers /time for a puzzle the user has no solves of.
func NoSolveHistory(p puzzle.Puzzle) string {
	return fmt.Sprintf("No solve history found for **%s**.", p.Key())
}

// NoPersonalBests answers /personal_bests for a puzzle the user has no bests
// for.
func NoPersonalBests(p puzzle.Puzzle) string {
	return fmt.Sprintf("No personal bests found for **%s**.", p.Key())
}

// Deleted confirms /delete_time.
func Deleted(timeID int64) string {
	return fmt.Sprintf("Successfully deleted record `%d`.", timeID)
}

// Adjusted confirms /adjust_time: the time before and after for a +2, or that
// the solve is now a DNF.
func Adjusted(timeID int64, before, after solve.Attempt) string {
	if after.Penalty == solve.PenaltyDNF {
		return fmt.Sprintf("Successfully adjusted time `%d`: Marked as DNF", timeID)
	}
	return fmt.Sprintf("Successfully adjusted time `%d`: %s -> %s (+2)", timeID, effective(before), effective(after))
}

// Seconds shows a time of whole centiseconds in seconds with two decimals,
// such as "12.34s". A time over a minute stays in seconds: "75.23s".
func Seconds(d time.Duration) string {
	cs := int64(d / solve.Centisecond)
	return fmt.Sprintf("%d.%02ds", cs/100, cs%100)
}

// Mean shows an average: its time, or "DNF" for a DNF average.
func Mean(m solve.Mean) string {
	if m.DNF {
		return "DNF"
	}
	return Seconds(m.Duration)
}

// effective shows the time that counts: the stopped time plus a +2, or, for a
// DNF, the stopped time.
func effective(a solve.Attempt) string {
	if t, ok := a.Effective(); ok {
		return Seconds(t)
	}
	return Seconds(a.Raw)
}

// attemptTime shows one solve in /time: the time that counts, marked "(+2)",
// or the stopped time marked "(DNF)".
func attemptTime(a solve.Attempt) string {
	switch a.Penalty {
	case solve.PenaltyPlus2:
		return effective(a) + " (+2)"
	case solve.PenaltyDNF:
		return effective(a) + " (DNF)"
	}
	return effective(a)
}

// orNA shows *v with show, or "N/A" when v is nil: a best or an average that
// isn't set.
func orNA[T any](v *T, show func(T) string) string {
	if v == nil {
		return "N/A"
	}
	return show(*v)
}

// SolveTimes is the /time embed: the latest solves, newest first, with the
// current Ao5 and Ao12 (nil when there are too few solves).
func SolveTimes(username string, p puzzle.Puzzle, attempts []solve.Attempt, ao5, ao12 *solve.Mean) discord.EmbedRequest {
	ids := make([]string, len(attempts))
	times := make([]string, len(attempts))
	for i, a := range attempts {
		ids[i] = fmt.Sprint(a.ID)
		times[i] = attemptTime(a)
	}
	return discord.EmbedRequest{
		Title:       fmt.Sprintf("%s's %s Solve Times", username, p.Key()),
		Description: fmt.Sprintf("Showing your 15 most recent solves for **%s**.", p.Key()),
		Color:       ColorBlue,
		Fields: []discord.EmbedFieldRequest{
			{Name: "ID", Value: strings.Join(ids, "\n"), Inline: true},
			{Name: "Time", Value: strings.Join(times, "\n"), Inline: true},
			{Name: "Stats", Value: "**Ao5:** " + orNA(ao5, Mean) + "\n**Ao12:** " + orNA(ao12, Mean), Inline: true},
		},
	}
}

// PersonalBests is the /personal_bests embed. A best that isn't set shows
// "N/A". For level.Puzzle it also shows the user's level and the next one.
func PersonalBests(username string, p puzzle.Puzzle, b solve.PersonalBests) discord.EmbedRequest {
	e := discord.EmbedRequest{
		Title: fmt.Sprintf("%s's Personal Bests for %s", username, p.Key()),
		Color: ColorGold,
		Fields: []discord.EmbedFieldRequest{
			{Name: "Best Single", Value: orNA(b.Single, Seconds)},
			{Name: "Best Ao5", Value: orNA(b.Ao5, Seconds)},
			{Name: "Best Ao12", Value: orNA(b.Ao12, Seconds)},
		},
	}
	if p == level.Puzzle {
		e.Fields = append(e.Fields, discord.EmbedFieldRequest{Name: "Level", Value: levelProgress(b.Ao12)})
	}
	return e
}
