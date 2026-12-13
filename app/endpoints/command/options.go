package command

import (
	"errors"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
)

// puzzleOption is the optional "puzzle" option, with every puzzle as a choice:
// its label is the puzzle's name, its value the puzzle's key.
func puzzleOption(description string) discord.CommandOptionRequest {
	all := puzzle.All()
	choices := make([]discord.OptionChoiceRequest, len(all))
	for i, p := range all {
		choices[i] = discord.OptionChoiceRequest{Name: p.Name(), Value: p.Key()}
	}
	return discord.CommandOptionRequest{
		Type:        discord.OptionString,
		Name:        "puzzle",
		Description: description,
		Choices:     choices,
	}
}

// puzzleFrom returns the puzzle the user chose, or 3x3 if they left the
// option out.
func puzzleFrom(in *discord.Interaction) (puzzle.Puzzle, error) {
	key, ok, err := in.Data.StringOption("puzzle")
	if err != nil {
		return 0, err
	}
	if !ok {
		return puzzle.Cube3, nil
	}
	return puzzle.Parse(key)
}

// timeIDOption is the required "timeid" option: a solve's ID, as /time shows
// it.
func timeIDOption(description string) discord.CommandOptionRequest {
	return discord.CommandOptionRequest{
		Type:        discord.OptionInteger,
		Name:        "timeid",
		Description: description,
		Required:    true,
	}
}

// timeIDFrom returns the solve ID the user gave.
func timeIDFrom(in *discord.Interaction) (int64, error) {
	id, ok, err := in.Data.IntOption("timeid")
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, errors.New("command: the required timeid option is missing")
	}
	return id, nil
}
