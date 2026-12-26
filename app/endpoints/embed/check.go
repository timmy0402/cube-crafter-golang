package embed

import (
	"fmt"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
)

// CheckFailed answers /check when the Scrambler fails.
const CheckFailed = "Failed to check the solution. Please try again later."

// maxCheckRefused is the most characters CheckRefused returns: what a
// message's content may have.
const maxCheckRefused = 2000

// CheckRefused answers a /check whose moves the Scrambler refused, with its
// reason, such as "Not a valid 3x3x3 Cube solution: move 3, Q, is unknown or
// can't be done there". A reason too long for a message is cut: it repeats the
// user's text.
func CheckRefused(detail string) string {
	r := []rune(detail)
	if len(r) <= maxCheckRefused {
		return detail
	}
	return string(r[:maxCheckRefused-1]) + "…"
}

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
