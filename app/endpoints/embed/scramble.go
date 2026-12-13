package embed

import (
	"fmt"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
)

// ScrambleFailed answers /scramble and /sessions when the Scrambler fails.
const ScrambleFailed = "Failed to retrieve scramble. Please try again later."

// TooManyScrambles refuses a /sessions that asks for more scrambles than the
// puzzle allows.
func TooManyScrambles(limit, asked int) string {
	return fmt.Sprintf("Maximum is **%d** scrambles for this puzzle. You requested %d.", limit, asked)
}

// Scramble is /scramble's embed: the moves, and the picture uploaded with the
// message as imageFile.
func Scramble(p puzzle.Puzzle, moves, imageFile string) discord.EmbedRequest {
	return discord.EmbedRequest{
		Title:       fmt.Sprintf("Your %s Scramble", p.Key()),
		Description: moves,
		Color:       ColorAzure,
		Image:       &discord.EmbedImageRequest{URL: "attachment://" + imageFile},
	}
}
