package discord

import "slices"

// Permissions is a bit set of what a member may do.
type Permissions uint64

// The permissions the bot checks.
const (
	PermissionAdministrator Permissions = 1 << 3
	PermissionViewChannel   Permissions = 1 << 10
	PermissionSendMessages  Permissions = 1 << 11
	PermissionEmbedLinks    Permissions = 1 << 14
	PermissionManageRoles   Permissions = 1 << 28

	// permissionAll is what the guild's owner and an administrator have.
	permissionAll = ^Permissions(0)
)

// Has reports whether p includes every permission in want.
func (p Permissions) Has(want Permissions) bool { return p&want == want }

// ChannelPermissions returns what the member with this user ID may do in ch,
// following Discord's "Permission Overwrites" rules: the owner may do
// everything; otherwise the @everyone role's permissions and those of each of
// the member's roles are joined, ADMINISTRATOR allows everything, and the
// channel's overwrites apply in order: @everyone's, then the member's roles'
// together, then the member's own, each removing its denied bits before
// adding its allowed ones. ok is false when g doesn't list the member.
func (g GuildCreate) ChannelPermissions(userID int64, ch Channel) (p Permissions, ok bool) {
	if userID == g.OwnerID {
		return permissionAll, true
	}
	i := slices.IndexFunc(g.Members, func(m Member) bool { return m.UserID == userID })
	if i < 0 {
		return 0, false
	}
	member := g.Members[i]
	hasRole := func(id int64) bool { return slices.Contains(member.Roles, id) }

	// The @everyone role has the guild's ID.
	for _, r := range g.Roles {
		if r.ID == g.ID || hasRole(r.ID) {
			p |= r.Permissions
		}
	}
	if p.Has(PermissionAdministrator) {
		return permissionAll, true
	}

	for _, o := range ch.Overwrites {
		if o.Type == OverwriteRole && o.ID == g.ID {
			p = p&^o.Deny | o.Allow
		}
	}
	var allow, deny Permissions
	for _, o := range ch.Overwrites {
		if o.Type == OverwriteRole && o.ID != g.ID && hasRole(o.ID) {
			allow |= o.Allow
			deny |= o.Deny
		}
	}
	p = p&^deny | allow
	for _, o := range ch.Overwrites {
		if o.Type == OverwriteMember && o.ID == userID {
			p = p&^o.Deny | o.Allow
		}
	}
	return p, true
}
