package command

import (
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/endpoints/component"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/endpoints/session"
	"cubecrafter/app/usecase"
)

// testDaily is the challenge the tests' StartDaily returns.
var testDaily = challenge.Daily{
	Date:     civil.Date{Year: 2026, Month: time.December, Day: 17},
	Puzzle:   puzzle.Cube3,
	Scramble: "R U R' U' F2",
	Image:    "iVBOR-daily",
}

// timersLeft runs fn in fake time with an empty timer store, and returns how
// many timers fn left in it: each one left times out once its idle wait has
// passed, and is counted then.
func timersLeft(t *testing.T, fn func(t *testing.T, timers *session.Store)) int {
	t.Helper()
	var left atomic.Int32
	synctest.Test(t, func(t *testing.T) {
		timers := session.NewStore(session.IdleTimeout, func(session.Timer) { left.Add(1) })
		fn(t, timers)
		time.Sleep(session.IdleTimeout + time.Second)
		synctest.Wait()
	})
	return int(left.Load())
}

func TestDailyDefinition(t *testing.T) {
	d := daily(nil, nil, nil).Definition
	if d.Name != "daily" || len(d.Options) != 0 {
		t.Errorf("definition = %+v, want /daily with no options", d)
	}
}

// /daily answers at once, seen only by the user: today's scramble with its
// picture and a daily timer, then the reminder offer under it.
func TestDaily(t *testing.T) {
	left := timersLeft(t, func(t *testing.T, timers *session.Store) {
		uc := &fakeStartDaily{res: usecase.StartDailyResult{Daily: testDaily, OfferReminder: true}}
		var gotImage string
		rr := route(t, daily(uc, fakeImage(&gotImage, []byte("prepared png"), nil), timers), `[]`)

		rr.wantCalls(t, "callback 4", "followup")
		msg := rr.callbacks[0].Data
		if msg == nil || msg.Content != embed.StopwatchPrompt || msg.Flags&discord.MessageFlagEphemeral == 0 {
			t.Fatalf("reply = %+v, want the prompt, seen only by the user", msg)
		}
		if len(msg.Embeds) != 1 {
			t.Fatalf("reply has %d embeds, want 1", len(msg.Embeds))
		}
		e := msg.Embeds[0]
		if e.Title != "Your 3x3 Scramble" || e.Description != "R U R' U' F2" || e.Color != embed.ColorAzure || e.Image == nil || e.Image.URL != "attachment://daily_rubiks_cube.png" {
			t.Errorf("embed = %+v (image %+v), want today's scramble showing daily_rubiks_cube.png", e, e.Image)
		}
		if len(msg.Files) != 1 || msg.Files[0].Name != "daily_rubiks_cube.png" || string(msg.Files[0].Data) != "prepared png" {
			t.Errorf("files = %+v, want the prepared picture as daily_rubiks_cube.png", msg.Files)
		}
		if uc.gotID != testUserID || gotImage != "iVBOR-daily" {
			t.Errorf("asked for user %d and prepared %q, want %d and today's picture", uc.gotID, gotImage, testUserID)
		}
		// A daily timer for today's date: its Confirm enters the solve for the
		// scramble shown, and it has no Delete.
		tm := wantNewTimer(t, msg.Components, timers)
		if tm.OwnerID != testUserID || tm.Username != testUsername || tm.Puzzle != puzzle.Cube3 || tm.DailyDate != testDaily.Date || tm.AppID != 200 || tm.Token != "tok" {
			t.Errorf("timer = %+v, want the user's 3x3 daily timer for %v with the command's token", tm, testDaily.Date)
		}

		f := rr.followups[0]
		if f.Content != "Want a daily reminder? Click below to set a time and timezone." || f.Flags&discord.MessageFlagEphemeral == 0 {
			t.Errorf("follow-up = %q, ephemeral %v; want the offer, seen only by the user", f.Content, f.Flags&discord.MessageFlagEphemeral != 0)
		}
		if !reflect.DeepEqual(f.Components, component.RemindMeButton()) {
			t.Errorf("follow-up components = %+v, want the Remind me daily button", f.Components)
		}
	})
	if left != 1 {
		t.Errorf("%d timers in the store, want the one shown", left)
	}
}

// A user who has set a reminder, on or off, isn't offered one.
func TestDailyNoOffer(t *testing.T) {
	uc := &fakeStartDaily{res: usecase.StartDailyResult{Daily: testDaily}}
	var gotImage string
	rr := route(t, daily(uc, fakeImage(&gotImage, []byte("prepared png"), nil), newTimers()), `[]`)

	rr.wantCalls(t, "callback 4")
}

// The answers with no timer: each is a line only the user sees, and no timer
// or offer comes with it.
func TestDailyNoTimer(t *testing.T) {
	entered := func(raw time.Duration, p solve.Penalty) usecase.StartDailyResult {
		return usecase.StartDailyResult{Entered: true, Entry: challenge.Entry{Attempt: solve.Attempt{Raw: raw, Penalty: p}}}
	}
	tests := []struct {
		name string
		uc   *fakeStartDaily
		want string
	}{
		{"entered", &fakeStartDaily{res: entered(12340*time.Millisecond, solve.PenaltyNone)}, "You already did your daily, your time is 12.34s. Come back tomorrow please ☺️"},
		{"entered with a +2", &fakeStartDaily{res: entered(12340*time.Millisecond, solve.PenaltyPlus2)}, "You already did your daily, your time is 14.34s (+2). Come back tomorrow please ☺️"},
		{"entered with a DNF", &fakeStartDaily{res: entered(12340*time.Millisecond, solve.PenaltyDNF)}, "You already did your daily, your time is 12.34s (DNF). Come back tomorrow please ☺️"},
		{"no scramble yet", &fakeStartDaily{err: usecase.ErrNoDailyScramble}, "Daily scramble not generated yet. Come back later."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			left := timersLeft(t, func(t *testing.T, timers *session.Store) {
				var gotImage string
				rr := route(t, daily(tt.uc, fakeImage(&gotImage, []byte("prepared png"), nil), timers), `[]`)

				rr.wantCalls(t, "callback 4")
				msg := rr.callbacks[0].Data
				wantText(t, msg, tt.want, true)
				if msg.Components != nil || len(msg.Files) != 0 || gotImage != "" {
					t.Errorf("components %+v, files %+v, picture prepared %q; want none", msg.Components, msg.Files, gotImage)
				}
			})
			if left != 0 {
				t.Errorf("%d timers left in the store, want none", left)
			}
		})
	}
}

// A failed read or a picture that can't be prepared fails the command, with
// the router's error line, seen only by the user, and leaves no timer.
func TestDailyFails(t *testing.T) {
	tests := []struct {
		name     string
		uc       *fakeStartDaily
		imageErr error
	}{
		{"read fails", &fakeStartDaily{err: errors.New("postgres: get daily scramble: connection reset")}, nil},
		{"picture fails", &fakeStartDaily{res: usecase.StartDailyResult{Daily: testDaily, OfferReminder: true}}, errors.New("imaging: decode PNG")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			left := timersLeft(t, func(t *testing.T, timers *session.Store) {
				var gotImage string
				rr := route(t, daily(tt.uc, fakeImage(&gotImage, nil, tt.imageErr), timers), `[]`)

				// No follow-up: the offer goes only with a timer.
				rr.wantCalls(t, "callback 4")
				wantText(t, rr.callbacks[0].Data, embed.CommandFailed, true)
			})
			if left != 0 {
				t.Errorf("%d timers left in the store, want none", left)
			}
		})
	}
}
