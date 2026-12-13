package command

import (
	"errors"
	"fmt"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// fakeImage records the picture it was given and returns out.
func fakeImage(got *string, out []byte, err error) ImagePreparer {
	return func(b64 string) ([]byte, error) {
		*got = b64
		return out, err
	}
}

func TestScrambleDefinition(t *testing.T) {
	d := scramble(&fakeGetScramble{}, nil).Definition
	p := optionNamed(t, d, "puzzle")
	if !p.Required || len(p.Choices) != 11 {
		t.Errorf("puzzle option = required %v with %d choices, want required with all 11 puzzles", p.Required, len(p.Choices))
	}
}

// The scramble comes after a deferral, as an embed showing the prepared
// picture, which is uploaded with it.
func TestScramble(t *testing.T) {
	uc := &fakeGetScramble{res: usecase.Scramble{Text: "R U L' B", Image: "iVBOR-base64"}}
	var gotImage string
	rr := route(t, scramble(uc, fakeImage(&gotImage, []byte("prepared png"), nil)), `[{"name": "puzzle", "type": 3, "value": "PYRA"}]`)

	rr.wantCalls(t, "callback 5", "edit")
	msg := rr.onlyEdit(t)
	e := wantEmbed(t, &msg)
	want := discord.EmbedRequest{
		Title:       "Your PYRA Scramble",
		Description: "R U L' B",
		Color:       embed.ColorAzure,
		Image:       &discord.EmbedImageRequest{URL: "attachment://rubiks_cube.png"},
	}
	if e.Title != want.Title || e.Description != want.Description || e.Color != want.Color || e.Image == nil || *e.Image != *want.Image {
		t.Errorf("embed = %+v (image %+v), want %+v", e, e.Image, want)
	}
	if len(msg.Files) != 1 || msg.Files[0].Name != "rubiks_cube.png" || string(msg.Files[0].Data) != "prepared png" {
		t.Errorf("files = %+v, want the prepared picture as rubiks_cube.png", msg.Files)
	}
	if uc.gotPuzzle != puzzle.Pyraminx || gotImage != "iVBOR-base64" {
		t.Errorf("asked for %v and prepared %q, want PYRA and the Scrambler's picture", uc.gotPuzzle, gotImage)
	}
}

func TestScrambleScramblerDown(t *testing.T) {
	uc := &fakeGetScramble{err: fmt.Errorf("scrambler: timeout: %w", usecase.ErrScramblerUnavailable)}
	var gotImage string
	rr := route(t, scramble(uc, fakeImage(&gotImage, nil, nil)), `[{"name": "puzzle", "type": 3, "value": "3x3"}]`)

	rr.wantCalls(t, "callback 5", "edit")
	msg := rr.onlyEdit(t)
	wantText(t, &msg, embed.ScrambleFailed, false)
	if len(msg.Files) != 0 {
		t.Errorf("files = %+v, want none", msg.Files)
	}
}

// A picture that can't be prepared fails the command.
func TestScrambleImageFails(t *testing.T) {
	uc := &fakeGetScramble{res: usecase.Scramble{Text: "R", Image: "garbage"}}
	var gotImage string
	rr := route(t, scramble(uc, fakeImage(&gotImage, nil, errors.New("imaging: decode PNG"))), `[{"name": "puzzle", "type": 3, "value": "3x3"}]`)

	msg := rr.onlyEdit(t)
	wantText(t, &msg, embed.CommandFailed, false)
}
