// Package component holds the routes of buttons, menus and forms. Each file
// both builds its components, custom IDs included, and handles them, so the
// code that writes an ID sits next to the pattern that reads it.
package component

import (
	"context"
	"slices"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/catalog"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/levelrole"
	"cubecrafter/app/endpoints/session"
	"cubecrafter/app/usecase"
)

// Route is one component route: a custom ID pattern, as Router.Component
// takes it, and its handler.
type Route struct {
	Pattern string
	Handler endpoints.Handler
}

// Deps is what the component handlers need from the rest of the bot.
type Deps struct {
	Timers      *session.Store
	RecordSolve RecordSolve
	// LevelRoles checks the user's level roles after a 3x3 solve is saved.
	LevelRoles  *levelrole.Check
	SetReminder SetReminder
	// GetTrainerCase gives /train's Next its scramble.
	GetTrainerCase GetTrainerCase
	// Algorithms are the pictures /oll, /pll and /train's Show algorithm show;
	// the zero Images shows text only.
	Algorithms catalog.Images
}

// RecordSolve saves a timer's solve. *usecase.RecordSolve satisfies it.
type RecordSolve interface {
	Execute(ctx context.Context, in usecase.RecordSolveInput) (usecase.RecordSolveResult, error)
}

// SetReminder sets a user's daily reminder. *usecase.SetReminder satisfies it.
type SetReminder interface {
	Execute(ctx context.Context, in usecase.SetReminderInput) (reminder.Schedule, error)
}

// GetTrainerCase gives a scramble that leads to a case.
// *usecase.GetTrainerCase satisfies it.
type GetTrainerCase interface {
	Execute(ctx context.Context, set, caseID string) (usecase.TrainerCase, error)
}

// MessageEditor edits the original response of an interaction.
// *discord.Service satisfies it.
type MessageEditor interface {
	EditOriginalResponse(ctx context.Context, appID int64, token string, m discord.MessageRequest) error
}

// All returns every component route.
func All(deps Deps) []Route {
	return slices.Concat(
		timerRoutes(deps.Timers, deps.RecordSolve, deps.LevelRoles),
		reminderRoutes(deps.SetReminder),
		algorithmRoutes(deps.Algorithms),
		trainRoutes(deps.GetTrainerCase, deps.Algorithms),
	)
}

// update is a reply that changes the message the component is on: its embed,
// and its components (nil keeps them, empty removes them).
func update(e discord.EmbedRequest, components []discord.ComponentRequest) *discord.InteractionCallbackRequest {
	return &discord.InteractionCallbackRequest{
		Type: discord.CallbackUpdateMessage,
		Data: &discord.MessageRequest{Embeds: []discord.EmbedRequest{e}, Components: components},
	}
}

// noComponents removes every component from a message: an empty slice, not a
// nil one, which would keep them.
func noComponents() []discord.ComponentRequest {
	return []discord.ComponentRequest{}
}

// acknowledge answers a click without changing anything.
func acknowledge() *discord.InteractionCallbackRequest {
	return &discord.InteractionCallbackRequest{Type: discord.CallbackDeferredUpdateMessage}
}

// ephemeral is a new message only the user who clicked sees.
func ephemeral(content string) *discord.InteractionCallbackRequest {
	return &discord.InteractionCallbackRequest{
		Type: discord.CallbackChannelMessage,
		Data: &discord.MessageRequest{Content: content, Flags: discord.MessageFlagEphemeral},
	}
}
