package discord

import "testing"

func TestChannelPermissions(t *testing.T) {
	const (
		guildID = 100 // also the @everyone role's ID
		ownerID = 1
		botID   = 900
		botRole = 200
		modRole = 300
		fanRole = 400 // no permissions of its own
	)
	view, send, embed := PermissionViewChannel, PermissionSendMessages, PermissionEmbedLinks
	guild := func(everyone Permissions, botRoles ...int64) GuildCreate {
		return GuildCreate{
			ID: guildID, OwnerID: ownerID,
			Roles: []Role{
				{ID: guildID, Permissions: everyone},
				{ID: botRole, Permissions: send | embed},
				{ID: modRole, Permissions: PermissionAdministrator},
				{ID: fanRole},
			},
			Members: []Member{{UserID: botID, Roles: botRoles}},
		}
	}
	channel := func(overwrites ...PermissionOverwrite) Channel { return Channel{ID: 10, Overwrites: overwrites} }
	role := func(id int64, allow, deny Permissions) PermissionOverwrite {
		return PermissionOverwrite{ID: id, Type: OverwriteRole, Allow: allow, Deny: deny}
	}
	member := func(id int64, allow, deny Permissions) PermissionOverwrite {
		return PermissionOverwrite{ID: id, Type: OverwriteMember, Allow: allow, Deny: deny}
	}

	tests := []struct {
		name   string
		g      GuildCreate
		userID int64
		ch     Channel
		want   Permissions
		wantOK bool
	}{
		{"@everyone and the bot's role joined", guild(view, botRole), botID, channel(), view | send | embed, true},
		{"a role the bot lacks gives nothing", guild(view), botID, channel(), view, true},
		{"the owner may do everything", guild(0), ownerID, channel(role(guildID, 0, view)), permissionAll, true},
		{"administrator may do everything, overwrites aside", guild(0, modRole), botID, channel(member(botID, 0, view|send)), permissionAll, true},
		{"@everyone's overwrite denies view", guild(view, botRole), botID, channel(role(guildID, 0, view)), send | embed, true},
		{"a role's overwrite allows view back", guild(view, botRole), botID, channel(role(guildID, 0, view), role(botRole, view, 0)), view | send | embed, true},
		// Role overwrites are joined first, then applied deny-then-allow: one
		// role's allow beats another's deny, whatever their order.
		{"role overwrites joined: allow beats deny", guild(view, botRole, fanRole), botID,
			channel(role(botRole, 0, send), role(fanRole, send, 0)), view | send | embed, true},
		{"a role's deny with no allow elsewhere", guild(view, botRole, fanRole), botID,
			channel(role(botRole, 0, send)), view | embed, true},
		{"the member's overwrite comes last", guild(view, botRole), botID, channel(role(botRole, 0, send), member(botID, send, 0)), view | send | embed, true},
		{"the member's deny beats a role's allow", guild(0, botRole), botID, channel(role(botRole, view, 0), member(botID, 0, view)), send | embed, true},
		{"someone else's member overwrite doesn't apply", guild(view, botRole), botID, channel(member(42, 0, view)), view | send | embed, true},
		{"a member not in the event", guild(view), 42, channel(), 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := tt.g.ChannelPermissions(tt.userID, tt.ch)
			if got != tt.want || ok != tt.wantOK {
				t.Fatalf("ChannelPermissions = %b, %v; want %b, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestPermissionsHas(t *testing.T) {
	p := PermissionViewChannel | PermissionSendMessages
	if !p.Has(PermissionViewChannel | PermissionSendMessages) {
		t.Error("Has(view|send) = false, want true")
	}
	if p.Has(PermissionViewChannel | PermissionEmbedLinks) {
		t.Error("Has(view|embed) = true, want false: embed is missing")
	}
}
