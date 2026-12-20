// Package aclutil changes Mumble access lists the way Sona Chat needs, the
// same on Linux (Barnard's actions menu) and Windows (the window's menus):
// channel passwords, administrators and permissions for people.
//
// A password channel is two rules, the ones Mumble's own Password box
// writes: everyone ("all") may not enter, and whoever gave the password
// ("#" and the password: an access token) may. A server administrator is
// a registered person in Root's "admin" group; a channel administrator in
// that channel's own "admin" group. Other permissions are a rule for the
// person in a channel (and the channels inside it).
package aclutil

import (
	"fmt"
	"strings"

	"git.stormux.org/storm/barnard/gumble/gumble"
)

// AdminGroup is the group Mumble's own access lists give every power.
const AdminGroup = "admin"

// IsPasswordRule says whether a rule is one of the two a channel password
// is made of (see the top of this file).
func IsPasswordRule(rule *gumble.ACLRule) bool {
	if rule == nil || rule.Inherited || rule.User != nil || rule.Group == nil {
		return false
	}
	name := rule.Group.Name
	if name == gumble.ACLGroupEveryone {
		return rule.Denied == gumble.PermissionEnter && rule.Granted == 0
	}
	return strings.HasPrefix(name, "#") && rule.Granted == gumble.PermissionEnter && rule.Denied == 0
}

// HasPassword says whether a channel's own access list has a password.
func HasPassword(acl *gumble.ACL) bool {
	for _, rule := range acl.Rules {
		if IsPasswordRule(rule) && strings.HasPrefix(rule.Group.Name, "#") {
			return true
		}
	}
	return false
}

// SetPassword replaces the channel's password, or takes it away when
// password is "". Every other rule stays as it was.
func SetPassword(acl *gumble.ACL, password string) {
	kept := make([]*gumble.ACLRule, 0, len(acl.Rules)+2)
	for _, rule := range acl.Rules {
		if !IsPasswordRule(rule) {
			kept = append(kept, rule)
		}
	}
	if password != "" {
		kept = append(kept,
			&gumble.ACLRule{AppliesCurrent: true, Group: &gumble.ACLGroup{Name: gumble.ACLGroupEveryone},
				Denied: gumble.PermissionEnter},
			&gumble.ACLRule{AppliesCurrent: true, Group: &gumble.ACLGroup{Name: "#" + password},
				Granted: gumble.PermissionEnter})
	}
	acl.Rules = kept
}

// ValidPassword says what is wrong with a password, or "" when it is fine.
// A space would split it in Mumble's group name.
func ValidPassword(password string) string {
	if password == "" {
		return "the password can't be empty"
	}
	if strings.ContainsAny(password, " \t\r\n") {
		return "the password can't have spaces in it"
	}
	return ""
}

// PersonPermissions are the permissions offered per person, in plain words.
var PersonPermissions = []struct {
	Words      string
	Permission gumble.Permission
}{
	{"go into the channel", gumble.PermissionEnter},
	{"speak", gumble.PermissionSpeak},
	{"write messages", gumble.PermissionTextMessage},
	{"make channels", gumble.PermissionMakeChannel},
	{"move people", gumble.PermissionMove},
	{"mute and deafen others", gumble.PermissionMuteDeafen},
	{"kick", gumble.PermissionKick},
	{"ban", gumble.PermissionBan},
}

// FindGroup returns the access list's group by name, or adds a local one
// that takes the parent's members, as Mumble's own groups do.
func FindGroup(acl *gumble.ACL, name string) *gumble.ACLGroup {
	for _, g := range acl.Groups {
		if g.Name == name {
			return g
		}
	}
	g := &gumble.ACLGroup{Name: name, InheritUsers: true, Inheritable: true}
	acl.Groups = append(acl.Groups, g)
	return g
}

// InGroup says whether a registered person is in a group, its own members
// or the ones it takes from the parent channel, and not taken out here.
func InGroup(g *gumble.ACLGroup, userID uint32) bool {
	if g == nil {
		return false
	}
	if _, out := g.UsersRemove[userID]; out {
		return false
	}
	_, added := g.UsersAdd[userID]
	_, inherited := g.UsersInherited[userID]
	return added || inherited
}

// SetGroupMember puts a registered person in a group or takes them out.
// It says whether anything changed.
func SetGroupMember(acl *gumble.ACL, name string, userID uint32, member bool) bool {
	g := FindGroup(acl, name)
	if InGroup(g, userID) == member {
		return false
	}
	if g.UsersAdd == nil {
		g.UsersAdd = map[uint32]*gumble.ACLUser{}
	}
	if g.UsersRemove == nil {
		g.UsersRemove = map[uint32]*gumble.ACLUser{}
	}
	if member {
		delete(g.UsersRemove, userID)
		g.UsersAdd[userID] = &gumble.ACLUser{UserID: userID}
	} else {
		delete(g.UsersAdd, userID)
		if _, inherited := g.UsersInherited[userID]; inherited {
			// From the parent channel: take them out here only.
			g.UsersRemove[userID] = &gumble.ACLUser{UserID: userID}
		}
	}
	return true
}

// PersonRule is the channel's own rule for a registered person, made when
// make is true and there is none (for this channel and those inside it).
func PersonRule(acl *gumble.ACL, userID uint32, make bool) *gumble.ACLRule {
	for _, rule := range acl.Rules {
		if !rule.Inherited && rule.User != nil && rule.User.UserID == userID {
			return rule
		}
	}
	if !make {
		return nil
	}
	rule := &gumble.ACLRule{AppliesCurrent: true, AppliesChildren: true,
		User: &gumble.ACLUser{UserID: userID}}
	acl.Rules = append(acl.Rules, rule)
	return rule
}

// SetPersonPermission allows, denies or clears ("default") one permission
// for a person. It says whether anything changed.
func SetPersonPermission(acl *gumble.ACL, userID uint32, permission gumble.Permission, how string) bool {
	rule := PersonRule(acl, userID, how != "default")
	if rule == nil {
		return false
	}
	granted, denied := rule.Granted, rule.Denied
	switch how {
	case "allow":
		rule.Granted |= permission
		rule.Denied &^= permission
	case "deny":
		rule.Denied |= permission
		rule.Granted &^= permission
	default:
		rule.Granted &^= permission
		rule.Denied &^= permission
	}
	if rule.Granted == 0 && rule.Denied == 0 {
		// Nothing left in it: the rule goes.
		kept := acl.Rules[:0]
		for _, r := range acl.Rules {
			if r != rule {
				kept = append(kept, r)
			}
		}
		acl.Rules = kept
	}
	return rule.Granted != granted || rule.Denied != denied
}

// DescribePerson says a person's roles and own rules in a channel.
func DescribePerson(acl *gumble.ACL, userID uint32, name string) string {
	parts := []string{}
	if InGroup(GroupByName(acl, AdminGroup), userID) {
		parts = append(parts, "administrator here")
	}
	if rule := PersonRule(acl, userID, false); rule != nil {
		for _, p := range PersonPermissions {
			switch {
			case rule.Granted&p.Permission != 0:
				parts = append(parts, "may "+p.Words)
			case rule.Denied&p.Permission != 0:
				parts = append(parts, "may not "+p.Words)
			}
		}
	}
	if len(parts) == 0 {
		return fmt.Sprintf("%s in %s: no role or rule of their own; the channel's usual rules apply", name, acl.Channel.Name)
	}
	return fmt.Sprintf("%s in %s: %s", name, acl.Channel.Name, strings.Join(parts, ", "))
}

func GroupByName(acl *gumble.ACL, name string) *gumble.ACLGroup {
	for _, g := range acl.Groups {
		if g.Name == name {
			return g
		}
	}
	return nil
}
