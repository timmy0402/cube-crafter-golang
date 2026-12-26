package embed

import (
	"fmt"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
)

// CheckFailed answers /check when the Scrambler fails.
const CheckFailed = "Failed to check the solution. Please try again later."

// Checked is /check's embed: whether the user's solution solves the scramble.
// It repeats only the scramble. A solution can have 5,000 characters, more than
// an embed's description holds.
func Checked(p puzzle.Puzzle, scramble string, solved bool) discord.EmbedRequest {
	if !solved {
		return discord.EmbedRequest{
			Title:       "Not Solved",
			Description: fmt.Sprintf("Your solution doesn't solve this %s scramble:\n\n%s", p.Name(), scramble),
			Color:       ColorRed,
		}
	}
	return discord.EmbedRequest{
		Title:       "Solved",
		Description: fmt.Sprintf("Your solution solves this %s scramble:\n\n%s", p.Name(), scramble),
		Color:       ColorGreen,
	}
}
