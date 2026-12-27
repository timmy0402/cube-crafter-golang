package puzzle

import "testing"

func TestCleanMoves(t *testing.T) {
	tests := []struct {
		name, moves, want string
	}{
		{"right quote", "R U’ R2’", "R U' R2'"},
		{"left quote", "R U‘", "R U'"},
		{"prime sign", "R′ U", "R' U"},
		{"already plain", "R U' F2", "R U' F2"},
		{"megaminx, with line breaks", "R++ D-- U’\nR-- D++ U", "R++ D-- U'\nR-- D++ U"},
		{"not a move", "hello", "hello"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CleanMoves(tt.moves); got != tt.want {
				t.Errorf("CleanMoves(%q) = %q, want %q", tt.moves, got, tt.want)
			}
		})
	}
}
