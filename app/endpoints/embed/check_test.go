package embed

import (
	"strings"
	"testing"
)

func TestCheckRefused(t *testing.T) {
	const limit = 2000 // Discord's limit for a message's content
	tests := []struct {
		name, detail, want string
	}{
		{"as the Scrambler says it", "move 3, Q, is unknown", "move 3, Q, is unknown"},
		{"just fits", strings.Repeat("é", limit), strings.Repeat("é", limit)},
		{"too long", strings.Repeat("é", limit+1), strings.Repeat("é", limit-1) + "…"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CheckRefused(tt.detail); got != tt.want {
				t.Errorf("CheckRefused = %.40q (%d bytes), want %.40q (%d bytes)", got, len(got), tt.want, len(tt.want))
			}
		})
	}
}
