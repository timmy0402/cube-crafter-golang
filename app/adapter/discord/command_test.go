package discord

import (
	"encoding/json/v2"
	"testing"
)

// Discord takes the permissions as a string, and leaves a command open to
// everyone when they are left out.
func TestCommandDefaultMemberPermissions(t *testing.T) {
	tests := []struct {
		p    Permissions
		want string
	}{
		{0, `{"name":"x","description":"y"}`},
		{PermissionManageRoles, `{"name":"x","description":"y","default_member_permissions":"268435456"}`},
	}
	for _, tt := range tests {
		got, err := json.Marshal(ApplicationCommandRequest{Name: "x", Description: "y", DefaultMemberPermissions: tt.p})
		if err != nil || string(got) != tt.want {
			t.Errorf("permissions %d: %s, %v; want %s", tt.p, got, err, tt.want)
		}
	}
}
