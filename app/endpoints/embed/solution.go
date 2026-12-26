package embed

import (
	"fmt"
	"strings"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
)

// SolutionFailed answers /solve when the Scrambler fails.
const SolutionFailed = "Failed to find a solution. Please try again later."

// Solution is /solve's embed: the scramble, the moves that solve it and how
// many they are. An empty solution means the scramble leaves the puzzle solved.
//
// The text is in the description, not in fields: Discord refuses a field with a
// blank value, and nothing here checks that the scramble is not blank.
func Solution(p puzzle.Puzzle, scramble, solution string) discord.EmbedRequest {
	e := discord.EmbedRequest{
		Title: fmt.Sprintf("Your %s Solution", p.Key()),
		Color: ColorAzure,
	}
	moves := len(strings.Fields(solution))
	if moves == 0 {
		e.Description = fmt.Sprintf("**Scramble**\n%s\n\nThis scramble leaves the puzzle already solved.", scramble)
		return e
	}
	unit := "moves"
	if moves == 1 {
		unit = "move"
	}
	e.Description = fmt.Sprintf("**Scramble**\n%s\n\n**Solution** (%d %s)\n%s", scramble, moves, unit, solution)
	e.Footer = &discord.EmbedFooterRequest{Text: "Found by a computer, not a human method."}
	return e
}
