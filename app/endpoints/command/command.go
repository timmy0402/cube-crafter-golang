// Package command holds the slash commands, one file each. All is the single
// list that both registration and routing use.
package command

import (
	"context"
	"encoding/base64"
	"fmt"
	"iter"
	"maps"
	"slices"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/catalog"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/levelrole"
	"cubecrafter/app/endpoints/session"
	"cubecrafter/app/usecase"
)

// Command is a slash command's definition, as registered with Discord, and
// the handlers the router sends it to: Handler for a command used on its own,
// or one handler per subcommand, by the subcommand's name.
type Command struct {
	Definition  discord.ApplicationCommandRequest
	Handler     endpoints.Handler
	Subcommands map[string]endpoints.Handler
}

// Routes yields the router keys of the command with their handlers: its name
// for Handler, and "name subcommand" for each subcommand, in name order.
func (c Command) Routes() iter.Seq2[string, endpoints.Handler] {
	return func(yield func(string, endpoints.Handler) bool) {
		if c.Handler != nil && !yield(c.Definition.Name, c.Handler) {
			return
		}
		for _, sub := range slices.Sorted(maps.Keys(c.Subcommands)) {
			if !yield(c.Definition.Name+" "+sub, c.Subcommands[sub]) {
				return
			}
		}
	}
}

// Deps is what the handlers need from the rest of the bot.
type Deps struct {
	AppID         int64 // the bot's application ID, for the invite link
	SolveHistory  SolveHistory
	PersonalBests PersonalBests
	DeleteSolve   DeleteSolve
	AdjustSolve   AdjustSolve
	GetScramble   GetScramble
	GetSessions   GetSessions
	SolveScramble SolveScramble
	CheckSolution CheckSolution
	Leaderboard   Leaderboard
	StartDaily    StartDaily
	// GetTrainerCase gives /train its scramble.
	GetTrainerCase GetTrainerCase
	// ShowReminder and DisableReminder answer /reminder show and disable;
	// setting a reminder goes on in the component routes.
	ShowReminder    ShowReminder
	DisableReminder DisableReminder
	// EnableLevelRoles and DisableLevelRoles answer /level_roles on and off.
	EnableLevelRoles  EnableLevelRoles
	DisableLevelRoles DisableLevelRoles
	// LevelRoles checks the user's level roles after /delete_time,
	// /adjust_time and /personal_bests.
	LevelRoles *levelrole.Check
	// Timers holds the timers /stopwatch, /scramble and /daily show.
	Timers *session.Store
	// Algorithms are the pictures /oll and /pll show; the zero Images shows
	// text only.
	Algorithms catalog.Images
}

// The use cases the commands call, as the handlers see them. The types of the
// same names in app/usecase satisfy them.
type (
	SolveHistory interface {
		Execute(ctx context.Context, discordID int64, p puzzle.Puzzle) (usecase.SolveHistoryResult, error)
	}
	PersonalBests interface {
		Execute(ctx context.Context, discordID int64, p puzzle.Puzzle) (usecase.PersonalBestsResult, error)
	}
	DeleteSolve interface {
		Execute(ctx context.Context, in usecase.DeleteSolveInput) error
	}
	AdjustSolve interface {
		Execute(ctx context.Context, in usecase.AdjustSolveInput) (usecase.AdjustSolveResult, error)
	}
	GetScramble interface {
		Execute(ctx context.Context, p puzzle.Puzzle) (usecase.Scramble, error)
	}
	GetSessions interface {
		Execute(ctx context.Context, p puzzle.Puzzle, n int) ([]string, error)
	}
	SolveScramble interface {
		Execute(ctx context.Context, p puzzle.Puzzle, scramble string) (usecase.SolveScrambleResult, error)
	}
	CheckSolution interface {
		Execute(ctx context.Context, in usecase.CheckSolutionInput) (solved bool, err error)
	}
	Leaderboard interface {
		Execute(ctx context.Context, guildID int64) (usecase.LeaderboardResult, error)
	}
	StartDaily interface {
		Execute(ctx context.Context, discordID int64) (usecase.StartDailyResult, error)
	}
	GetTrainerCase interface {
		Execute(ctx context.Context, set, caseID string) (usecase.TrainerCase, error)
	}
	ShowReminder interface {
		Execute(ctx context.Context, discordID int64) (r reminder.Reminder, ok bool, err error)
	}
	DisableReminder interface {
		Execute(ctx context.Context, discordID int64) (found bool, err error)
	}
	EnableLevelRoles interface {
		Execute(ctx context.Context, guildID int64) (usecase.EnableLevelRolesResult, error)
	}
	DisableLevelRoles interface {
		Execute(ctx context.Context, guildID int64) (usecase.DisableLevelRolesResult, error)
	}
)

// All returns every command the bot has.
func All(deps Deps) []Command {
	return []Command{
		help(),
		invite(deps.AppID),
		solveTimes(deps.SolveHistory),
		personalBests(deps.PersonalBests, deps.LevelRoles),
		deleteTime(deps.DeleteSolve, deps.LevelRoles),
		adjustTime(deps.AdjustSolve, deps.LevelRoles),
		scramble(deps.GetScramble, deps.Timers),
		sessions(deps.GetSessions),
		solveScramble(deps.SolveScramble),
		leaderboard(deps.Leaderboard),
		stopwatch(deps.Timers),
		dailyReminder(deps.ShowReminder, deps.DisableReminder),
		daily(deps.StartDaily, deps.Timers),
		oll(deps.Algorithms),
		pll(deps.Algorithms),
		check(deps.CheckSolution),
		train(deps.GetTrainerCase),
		manageLevelRoles(deps.EnableLevelRoles, deps.DisableLevelRoles),
	}
}

// Definitions returns the definitions of cmds, for registration.
func Definitions(cmds []Command) []discord.ApplicationCommandRequest {
	defs := make([]discord.ApplicationCommandRequest, len(cmds))
	for i, c := range cmds {
		defs[i] = c.Definition
	}
	return defs
}

// embedReply is a public reply with one embed.
func embedReply(e discord.EmbedRequest) *discord.InteractionCallbackRequest {
	return &discord.InteractionCallbackRequest{
		Type: discord.CallbackChannelMessage,
		Data: &discord.MessageRequest{Embeds: []discord.EmbedRequest{e}},
	}
}

// pictureFile returns a scramble's picture, a base64 PNG, as a file to upload
// under name.
func pictureFile(name, b64 string) (discord.File, error) {
	png, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return discord.File{}, fmt.Errorf("command: decode %s: %w", name, err)
	}
	return discord.File{Name: name, Data: png}, nil
}

// textReply is a public reply with a line of text.
func textReply(content string) *discord.InteractionCallbackRequest {
	return &discord.InteractionCallbackRequest{
		Type: discord.CallbackChannelMessage,
		Data: &discord.MessageRequest{Content: content},
	}
}

// ephemeralReply is a line of text only the user who used the command sees:
// a refusal, or the answer to a command that found nothing to show.
func ephemeralReply(content string) *discord.InteractionCallbackRequest {
	return &discord.InteractionCallbackRequest{
		Type: discord.CallbackChannelMessage,
		Data: &discord.MessageRequest{Content: content, Flags: discord.MessageFlagEphemeral},
	}
}
