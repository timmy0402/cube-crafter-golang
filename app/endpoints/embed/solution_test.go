package embed

import (
	"testing"

	"cubecrafter/app/domain/puzzle"
)

func TestSolution(t *testing.T) {
	tests := []struct {
		name               string
		scramble, solution string
		want               string
		footer             bool
	}{
		{"several moves", "F R U R'", "R U' R' F'", "**Scramble**\nF R U R'\n\n**Solution** (4 moves)\nR U' R' F'", true},
		{"one move", "R", "R'", "**Scramble**\nR\n\n**Solution** (1 move)\nR'", true},
		{"already solved", "R R'", "", "**Scramble**\nR R'\n\nThis scramble leaves the puzzle already solved.", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := Solution(puzzle.Pyraminx, tt.scramble, tt.solution)
			if e.Title != "Your PYRA Solution" || e.Description != tt.want {
				t.Errorf("embed = %q, %q; want Your PYRA Solution, %q", e.Title, e.Description, tt.want)
			}
			if (e.Footer != nil) != tt.footer {
				t.Errorf("footer = %+v, want one: %v", e.Footer, tt.footer)
			}
		})
	}
}
