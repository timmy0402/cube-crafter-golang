package puzzle

import "strings"

// straightApostrophes turns the curly apostrophes, and the prime sign, that
// phones and web pages put after a move into the plain one notation uses.
var straightApostrophes = strings.NewReplacer("’", "'", "‘", "'", "′", "'")

// CleanMoves returns moves a user typed or pasted with their apostrophes made
// plain: "R U’" becomes "R U'". It doesn't check the moves.
func CleanMoves(s string) string { return straightApostrophes.Replace(s) }
