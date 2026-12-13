package command

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

func TestSessionsDefinition(t *testing.T) {
	d := sessions(&fakeGetSessions{}).Definition

	p := optionNamed(t, d, "puzzle")
	var keys []any
	for _, c := range p.Choices {
		keys = append(keys, c.Value)
	}
	if !p.Required || !slices.Equal(keys, []any{"2x2", "3x3", "4x4", "5x5", "6x6", "7x7"}) {
		t.Errorf("puzzle option = required %v, choices %v, want required with the six cubes", p.Required, keys)
	}

	c := optionNamed(t, d, "count")
	if c.Type != discord.OptionInteger || !c.Required || c.MinValue == nil || *c.MinValue != 1 || c.MaxValue == nil || *c.MaxValue != 10 {
		t.Errorf("count option = %+v, want a required integer from 1 to 10", c)
	}
}

// The scrambles come after a deferral, one blank line apart.
func TestSessions(t *testing.T) {
	uc := &fakeGetSessions{res: []string{"R U R'", "F2 D", "L' B"}}
	rr := route(t, sessions(uc), `[{"name": "puzzle", "type": 3, "value": "4x4"}, {"name": "count", "type": 4, "value": 3}]`)

	rr.wantCalls(t, "callback 5", "edit")
	msg := rr.onlyEdit(t)
	wantText(t, &msg, "R U R'\n\nF2 D\n\nL' B", false)
	if uc.gotPuzzle != puzzle.Cube4 || uc.gotCount != 3 {
		t.Errorf("asked for %d of %v, want 3 of 4x4", uc.gotCount, uc.gotPuzzle)
	}
}

// Too many scrambles is refused before the deferral, so only the user sees it,
// and the Scrambler isn't asked.
func TestSessionsTooMany(t *testing.T) {
	uc := &fakeGetSessions{res: []string{"R"}}
	rr := route(t, sessions(uc), `[{"name": "puzzle", "type": 3, "value": "7x7"}, {"name": "count", "type": 4, "value": 6}]`)

	rr.wantCalls(t, "callback 4")
	wantText(t, rr.callbacks[0].Data, "Maximum is **5** scrambles for this puzzle. You requested 6.", true)
	if uc.calls != 0 {
		t.Errorf("the use case ran %d times, want 0", uc.calls)
	}
}

func TestSessionsScramblerDown(t *testing.T) {
	uc := &fakeGetSessions{err: fmt.Errorf("scrambler: 503: %w", usecase.ErrScramblerUnavailable)}
	rr := route(t, sessions(uc), `[{"name": "puzzle", "type": 3, "value": "3x3"}, {"name": "count", "type": 4, "value": 5}]`)

	rr.wantCalls(t, "callback 5", "edit")
	msg := rr.onlyEdit(t)
	wantText(t, &msg, embed.ScrambleFailed, false)
}

// Scrambles too long for one message fail the command instead of being cut.
func TestSessionsTooLong(t *testing.T) {
	long := strings.Repeat("R ", 400)
	uc := &fakeGetSessions{res: []string{long, long, long}}
	rr := route(t, sessions(uc), `[{"name": "puzzle", "type": 3, "value": "7x7"}, {"name": "count", "type": 4, "value": 3}]`)

	msg := rr.onlyEdit(t)
	wantText(t, &msg, embed.CommandFailed, false)
}

func TestSessionsErrors(t *testing.T) {
	uc := &fakeGetSessions{err: errors.New("something else")}
	in := commandIn("sessions", strOpt("puzzle", "3x3"), intOpt("count", 2))
	if _, err := sessions(uc).Handler(t.Context(), in); err == nil {
		t.Error("handler = nil error, want the use case's error")
	}

	// A puzzle /sessions doesn't offer can only come from an old registration.
	in = commandIn("sessions", strOpt("puzzle", "PYRA"), intOpt("count", 2))
	if _, err := sessions(uc).Handler(t.Context(), in); !errors.Is(err, puzzle.ErrNoSessions) {
		t.Errorf("handler = %v, want ErrNoSessions", err)
	}

	in = commandIn("sessions", strOpt("puzzle", "3x3"))
	if _, err := sessions(uc).Handler(t.Context(), in); err == nil {
		t.Error("handler without count = nil error, want an error")
	}
}
