package embed

import (
	"fmt"
	"strings"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/level"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// The timer's text lines.
const (
	// StopwatchPrompt is the line /stopwatch shows above its buttons.
	StopwatchPrompt = "Click **Start** to begin timing. Click **Stop** when finished."
	// TimerTimedOut replaces that line, or appears above a /scramble, when a
	// timer times out.
	TimerTimedOut = "Your timer session has timed out."

	// Replies to a click that only the user who clicked sees.
	TimerNotYours   = "You cannot interact with this timer."
	TimerGone       = "This timer is no longer active."
	TimerNotStarted = "You must start the timer first!"

	// SaveFailed is added to the review when Confirm couldn't save the solve.
	SaveFailed = "Couldn't save your time. Press Confirm to try again."
)

// DailyNotSaved replaces a daily timer whose Confirm found that the user
// already has an entry for that day, from another daily timer.
func DailyNotSaved() discord.EmbedRequest {
	return discord.EmbedRequest{Title: "Solve Not Saved", Description: "You already did today's daily.", Color: ColorRed}
}

// TimerStarted is the timer while it runs.
func TimerStarted(p puzzle.Puzzle) discord.EmbedRequest {
	return discord.EmbedRequest{
		Title:       "Timer Started!",
		Description: fmt.Sprintf("Currently timing your **%s** solve.\nClick **Stop** when you are finished.", p.Key()),
		Color:       ColorGreen,
	}
}

// TimerReview is the stopped time, with its penalty, waiting for Confirm. note
// is a line added under it, or "" for none.
func TimerReview(a solve.Attempt, note string) discord.EmbedRequest {
	desc := "Time: **" + reviewTime(a) + "**\n\nConfirm to save, or adjust status."
	if note != "" {
		desc += "\n\n" + note
	}
	return discord.EmbedRequest{Title: "Review Result", Description: desc, Color: ColorOrange}
}

// reviewTime shows a stopped solve under review: "12.34s", "14.34s (+2)", or
// "DNF (12.34s)" with the stopped time.
func reviewTime(a solve.Attempt) string {
	switch a.Penalty {
	case solve.PenaltyPlus2:
		return effective(a) + " (+2)"
	case solve.PenaltyDNF:
		return "DNF (" + Seconds(a.Raw) + ")"
	}
	return Seconds(a.Raw)
}

// CompletedSolve is a solve the timer saved, with what saving it found.
type CompletedSolve struct {
	Username string
	Puzzle   puzzle.Puzzle
	Attempt  solve.Attempt
	// The personal bests the solve set.
	NewSingle, NewAo5, NewAo12 bool
	// NewLevel is the level the solve reached; no level when it reached none.
	NewLevel level.Level
	// The current averages, this solve included; nil when there are too few
	// solves.
	Ao5, Ao12 *solve.Mean
}

// SolveCompleted is the timer once its solve is saved: gold with a line for
// each new personal best and for a new level, green without.
func SolveCompleted(c CompletedSolve) discord.EmbedRequest {
	var news []string
	if c.NewSingle {
		news = append(news, "✨ **New Personal Best Single!**")
	}
	if c.NewAo5 {
		news = append(news, "🎉 **New Personal Best Ao5!**")
	}
	if c.NewAo12 {
		news = append(news, "🎊 **New Personal Best Ao12!**")
	}
	if c.NewLevel != 0 {
		news = append(news, "🏆 **You're now "+levelGoal(c.NewLevel)+"!**")
	}
	desc := fmt.Sprintf("**%s's %s** time is: **%s**\n", c.Username, c.Puzzle.Key(), completedTime(c.Attempt))
	color := ColorGreen
	if len(news) > 0 {
		desc += "\n" + strings.Join(news, "\n") + "\n"
		color = ColorGold
	} else {
		desc += "Your record has been saved.\n"
	}
	var fields []discord.EmbedFieldRequest
	if c.Ao5 != nil {
		fields = append(fields, discord.EmbedFieldRequest{Name: "Current Ao5", Value: Mean(*c.Ao5), Inline: true})
	}
	if c.Ao12 != nil {
		fields = append(fields, discord.EmbedFieldRequest{Name: "Current Ao12", Value: Mean(*c.Ao12), Inline: true})
	}
	return discord.EmbedRequest{
		Title:       "Solve Completed!",
		Description: desc,
		Color:       color,
		Fields:      fields,
		Footer:      &discord.EmbedFooterRequest{Text: "Puzzle: " + c.Puzzle.Key()},
	}
}

// completedTime shows a saved solve: "12.34s", "14.34s (+2)" with the +2
// added, or "DNF".
func completedTime(a solve.Attempt) string {
	switch a.Penalty {
	case solve.PenaltyPlus2:
		return effective(a) + " (+2)"
	case solve.PenaltyDNF:
		return "DNF"
	}
	return Seconds(a.Raw)
}

// SolveDiscarded is the timer after Delete.
func SolveDiscarded() discord.EmbedRequest {
	return discord.EmbedRequest{Title: "Solve Discarded", Description: "You deleted this solve.", Color: ColorRed}
}

// TimerCancelled is the timer after Cancel.
func TimerCancelled() discord.EmbedRequest {
	return discord.EmbedRequest{Title: "Timer Cancelled", Description: "The timing session was cancelled by the user.", Color: ColorRed}
}
