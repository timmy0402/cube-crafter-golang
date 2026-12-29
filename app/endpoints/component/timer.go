package component

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/level"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/endpoints/levelrole"
	"cubecrafter/app/endpoints/session"
	"cubecrafter/app/usecase"
)

// The last part of a timer button's custom ID: timer/{id}/{action}.
const (
	timerStart   = "start"
	timerStop    = "stop"
	timerPlus2   = "plus2"
	timerDNF     = "dnf"
	timerConfirm = "confirm"
	timerDelete  = "delete"
	timerCancel  = "cancel"
)

// timerCustomID is the custom ID of a timer's button.
func timerCustomID(timerID, action string) string {
	return "timer/" + timerID + "/" + action
}

// timerPattern is the route pattern of a timer button.
func timerPattern(action string) string {
	return timerCustomID("{id}", action)
}

// TimerButtons are the buttons of timer t in its state: Start, Stop and
// Cancel until Stop, Start disabled once the timer runs; then Confirm, +2, DNF
// and Delete, with no Delete on a daily timer.
func TimerButtons(t session.Timer) []discord.ComponentRequest {
	return timerButtons(t, false)
}

// timerButtons is TimerButtons, every button disabled with disableAll, as a
// timer that timed out or was cancelled shows them.
func timerButtons(t session.Timer, disableAll bool) []discord.ComponentRequest {
	button := func(label string, style discord.ButtonStyle, action string) discord.ButtonRequest {
		return discord.ButtonRequest{Style: style, Label: label, CustomID: timerCustomID(t.ID, action), Disabled: disableAll}
	}
	var buttons []discord.ButtonRequest
	switch t.State {
	case session.Ready, session.Running:
		start := button("Start", discord.ButtonSuccess, timerStart)
		start.Disabled = start.Disabled || t.State == session.Running
		buttons = []discord.ButtonRequest{
			start,
			button("Stop", discord.ButtonSecondary, timerStop),
			button("Cancel", discord.ButtonDanger, timerCancel),
		}
	default:
		buttons = []discord.ButtonRequest{
			button("Confirm", discord.ButtonSuccess, timerConfirm),
			button("+2", discord.ButtonSecondary, timerPlus2),
			button("DNF", discord.ButtonDanger, timerDNF),
		}
		if !t.IsDaily() {
			buttons = append(buttons, button("Delete", discord.ButtonDanger, timerDelete))
		}
	}
	row := make([]discord.ComponentRequest, len(buttons))
	for i, b := range buttons {
		row[i] = b
	}
	return []discord.ComponentRequest{discord.ActionRowRequest{Components: row}}
}

// timerRoutes are the routes of the timer's buttons.
func timerRoutes(timers *session.Store, record RecordSolve, levelRoles *levelrole.Check) []Route {
	h := timerHandlers{timers: timers, record: record, levelRoles: levelRoles}
	review := func(t session.Timer) *discord.InteractionCallbackRequest {
		return update(embed.TimerReview(t.Attempt, ""), TimerButtons(t))
	}
	return []Route{
		{timerPattern(timerStart), h.click(timers.Start, func(t session.Timer) *discord.InteractionCallbackRequest {
			return update(embed.TimerStarted(t.Puzzle), TimerButtons(t))
		})},
		{timerPattern(timerStop), h.click(timers.Stop, review)},
		{timerPattern(timerPlus2), h.click(timers.TogglePlus2, review)},
		{timerPattern(timerDNF), h.click(timers.ToggleDNF, review)},
		{timerPattern(timerConfirm), h.confirm},
		{timerPattern(timerDelete), h.click(timers.Delete, func(session.Timer) *discord.InteractionCallbackRequest {
			return update(embed.SolveDiscarded(), noComponents())
		})},
		{timerPattern(timerCancel), h.click(timers.Cancel, func(t session.Timer) *discord.InteractionCallbackRequest {
			return update(embed.TimerCancelled(), timerButtons(t, true))
		})},
	}
}

type timerHandlers struct {
	timers     *session.Store
	record     RecordSolve
	levelRoles *levelrole.Check
}

// clickOf is the click in, for the store.
func clickOf(in *discord.Interaction) session.Click {
	return session.Click{UserID: in.User.ID, AppID: in.ApplicationID, Token: in.Token}
}

// refusal is the reply to a click the store refused: a line only the clicker
// sees, or, for a click the timer can't take now (a second Confirm while the
// first saves, a stale button), an acknowledgement that changes nothing. ok
// is false for any other error.
func refusal(err error) (reply *discord.InteractionCallbackRequest, ok bool) {
	switch {
	case errors.Is(err, session.ErrGone):
		return ephemeral(embed.TimerGone), true
	case errors.Is(err, session.ErrNotOwner):
		return ephemeral(embed.TimerNotYours), true
	case errors.Is(err, session.ErrNotStarted):
		return ephemeral(embed.TimerNotStarted), true
	case errors.Is(err, session.ErrStale):
		return acknowledge(), true
	}
	return nil, false
}

// click is the handler of a button that changes the timer in one step: do
// changes it, and view shows the result.
func (h timerHandlers) click(do func(string, session.Click) (session.Timer, error), view func(session.Timer) *discord.InteractionCallbackRequest) endpoints.Handler {
	return func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		t, err := do(endpoints.PathValue(ctx, "id"), clickOf(in))
		if err != nil {
			if reply, ok := refusal(err); ok {
				return reply, nil
			}
			return nil, err
		}
		return view(t), nil
	}
}

// confirm saves the attempt. Saving can take longer than Discord's 3 seconds,
// so it defers, after the refusals, which stay private. While it saves, other
// clicks on the timer are acknowledged and change nothing, so a second
// Confirm can't save the attempt twice. If saving fails, the timer goes back
// to its review with a line saying so, and Confirm can be pressed again.
func (h timerHandlers) confirm(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
	id := endpoints.PathValue(ctx, "id")
	t, err := h.timers.BeginSave(id, clickOf(in))
	if err != nil {
		if reply, ok := refusal(err); ok {
			return reply, nil
		}
		return nil, err
	}
	// However this ends, a failed deferral or a panic included, the timer
	// leaves Saving: removed once its attempt is done with, otherwise back to
	// Review. Left in Saving, it would ignore every click and never time out.
	done := false
	defer func() { h.timers.EndSave(id, done) }()

	if err := endpoints.Defer(ctx); err != nil {
		return nil, err
	}
	res, err := h.record.Execute(ctx, usecase.RecordSolveInput{
		DiscordID: t.OwnerID,
		Username:  t.Username,
		Puzzle:    t.Puzzle,
		Attempt:   t.Attempt,
		DailyDate: t.DailyDate,
	})
	switch {
	case errors.Is(err, challenge.ErrAlreadyEntered):
		// Nothing was written, and the attempt can never be entered.
		done = true
		return update(embed.DailyNotSaved(), noComponents()), nil
	case err != nil:
		return update(embed.TimerReview(t.Attempt, embed.SaveFailed), TimerButtons(t)), err
	}
	// Saved: set before the reply is built, so a panic from here on can't
	// offer the attempt for saving a second time.
	done = true
	if t.Puzzle == level.Puzzle {
		h.levelRoles.AfterReply(ctx, in)
	}
	return update(embed.SolveCompleted(embed.CompletedSolve{
		Username:  t.Username,
		Puzzle:    t.Puzzle,
		Attempt:   t.Attempt,
		NewSingle: res.New.Single,
		NewAo5:    res.New.Ao5,
		NewAo12:   res.New.Ao12,
		NewLevel:  res.NewLevel,
		Ao5:       res.Ao5,
		Ao12:      res.Ao12,
	}), noComponents()), nil
}

// timeoutEditLimit bounds the edit that marks a timer as timed out. It has to
// fit in what session.RunningTimeout leaves of the token's 15 minutes.
const timeoutEditLimit = 30 * time.Second

// TimerExpired returns what a session.Store calls with a timer that timed
// out: it edits the timer's message to say so and disables its buttons,
// through the timer's latest token, which is always younger than its 15
// minutes. The embed stays as it was.
func TimerExpired(editor MessageEditor, log *slog.Logger) func(session.Timer) {
	return func(t session.Timer) {
		ctx, cancel := context.WithTimeout(context.Background(), timeoutEditLimit)
		defer cancel()
		err := editor.EditOriginalResponse(ctx, t.AppID, t.Token, discord.MessageRequest{
			Content:    embed.TimerTimedOut,
			Components: timerButtons(t, true),
		})
		if err != nil {
			log.Warn("component: mark timer timed out", "err", err, "timer", t.ID, "user", t.OwnerID)
			return
		}
		log.Info("component: timer timed out", "timer", t.ID, "user", t.OwnerID)
	}
}
