package main

// people.go: Sona Chat's roles and permissions for people, in the actions
// menu on a person.
//
// Mumble gives power through access lists. A server administrator is a
// registered person in the "admin" group of the Root channel: Root's
// rules give that group Write everywhere, which means every permission.
// A channel administrator is in that channel's own "admin" group. Other
// permissions are a rule for the person in a channel's access list (and
// the channels inside it): allowed, denied, or not set, so the channel's
// usual rules decide. Only registered people can have roles or rules,
// because the server knows them by their registration number.
//
// Each change fetches the channel's access list, changes only that one
// thing, and sends it back (changeACL in channels.go).

import (
	"fmt"
	"sort"
	"strings"

	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/uiterm"
)

// personPermissions are the permissions offered per person, in plain words.
var personPermissions = []struct {
	words      string
	permission gumble.Permission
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

const adminGroup = "admin"

// findGroup returns the access list's group by name, or adds a local one
// that takes the parent's members, as Mumble's own groups do.
func findGroup(acl *gumble.ACL, name string) *gumble.ACLGroup {
	for _, g := range acl.Groups {
		if g.Name == name {
			return g
		}
	}
	g := &gumble.ACLGroup{Name: name, InheritUsers: true, Inheritable: true}
	acl.Groups = append(acl.Groups, g)
	return g
}

// inGroup says whether a registered person is in a group, its own members
// or the ones it takes from the parent channel, and not taken out here.
func inGroup(g *gumble.ACLGroup, userID uint32) bool {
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

// setGroupMember puts a registered person in a group or takes them out.
// It says whether anything changed.
func setGroupMember(acl *gumble.ACL, name string, userID uint32, member bool) bool {
	g := findGroup(acl, name)
	if inGroup(g, userID) == member {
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

// personRule is the channel's own rule for a registered person, made when
// make is true and there is none (for this channel and those inside it).
func personRule(acl *gumble.ACL, userID uint32, make bool) *gumble.ACLRule {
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

// setPersonPermission allows, denies or clears ("default") one permission
// for a person. It says whether anything changed.
func setPersonPermission(acl *gumble.ACL, userID uint32, permission gumble.Permission, how string) bool {
	rule := personRule(acl, userID, how != "default")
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

// describePerson says a person's roles and own rules in a channel.
func describePerson(acl *gumble.ACL, userID uint32, name string) string {
	parts := []string{}
	if inGroup(groupByName(acl, adminGroup), userID) {
		parts = append(parts, "administrator here")
	}
	if rule := personRule(acl, userID, false); rule != nil {
		for _, p := range personPermissions {
			switch {
			case rule.Granted&p.permission != 0:
				parts = append(parts, "may "+p.words)
			case rule.Denied&p.permission != 0:
				parts = append(parts, "may not "+p.words)
			}
		}
	}
	if len(parts) == 0 {
		return fmt.Sprintf("%s in %s: no role or rule of their own; the channel's usual rules apply", name, acl.Channel.Name)
	}
	return fmt.Sprintf("%s in %s: %s", name, acl.Channel.Name, strings.Join(parts, ", "))
}

func groupByName(acl *gumble.ACL, name string) *gumble.ACLGroup {
	for _, g := range acl.Groups {
		if g.Name == name {
			return g
		}
	}
	return nil
}

// rootChannel is the server's Root channel.
func (b *Barnard) rootChannel() *gumble.Channel {
	var root *gumble.Channel
	b.Client.Do(func() { root = b.Client.Channels[0] })
	return root
}

// personItems: "Roles and permissions" on a person.
func (b *Barnard) personItems() []uiterm.TreeItem {
	u := b.adminTargetUser
	if u == nil || b.Client == nil || u.Channel == nil {
		return nil
	}
	root := b.rootChannel()
	canRoot := root != nil && b.adminCanChannel(root, gumble.PermissionWrite)
	canHere := b.adminCanChannel(u.Channel, gumble.PermissionWrite)
	if !canRoot && !canHere {
		return nil
	}
	name, ch := u.Name, u.Channel
	if !u.IsRegistered() {
		items := []uiterm.TreeItem{adminItem{
			label: name + " is not registered. Roles and permissions need registration"}}
		if b.adminCanRoot(gumble.PermissionRegister) {
			items = append(items, adminItem{label: "Register " + name, action: func() {
				u.Register()
				b.AddOutputLine(fmt.Sprintf("Register sent for %s. Open this menu again to give them roles. If the server says missing certificate, %s must make a certificate first (Sona Chat, Settings) and connect again.", name, name))
			}})
		}
		return items
	}
	userID := u.UserID
	items := []uiterm.TreeItem{}
	if canRoot {
		items = append(items,
			adminItem{label: "Make " + name + " a server administrator", action: func() {
				b.withACL(root, func(acl *gumble.ACL) bool {
					if !setGroupMember(acl, adminGroup, userID, true) {
						b.AddOutputLine(name + " is already a server administrator.")
						return false
					}
					b.AddOutputLine(name + " is now a server administrator: they can run every channel.")
					return true
				})
			}},
			adminItem{label: "Remove " + name + " as server administrator", action: func() {
				b.withACL(root, func(acl *gumble.ACL) bool {
					if !setGroupMember(acl, adminGroup, userID, false) {
						b.AddOutputLine(name + " is not a server administrator.")
						return false
					}
					b.AddOutputLine(name + " is no longer a server administrator.")
					return true
				})
			}})
	}
	if canHere && ch != root {
		items = append(items,
			adminItem{label: "Make " + name + " administrator of " + ch.Name, action: func() {
				b.withACL(ch, func(acl *gumble.ACL) bool {
					if !setGroupMember(acl, adminGroup, userID, true) {
						b.AddOutputLine(name + " is already an administrator of " + ch.Name + ".")
						return false
					}
					b.AddOutputLine(name + " is now an administrator of " + ch.Name + ".")
					return true
				})
			}},
			adminItem{label: "Remove " + name + " as administrator of " + ch.Name, action: func() {
				b.withACL(ch, func(acl *gumble.ACL) bool {
					if !setGroupMember(acl, adminGroup, userID, false) {
						b.AddOutputLine(name + " is not an administrator of " + ch.Name + " itself.")
						return false
					}
					b.AddOutputLine(name + " is no longer an administrator of " + ch.Name + ".")
					return true
				})
			}})
	}
	if canHere {
		items = append(items, adminItem{label: "Say " + name + "'s roles and permissions in " + ch.Name, action: func() {
			b.withACL(ch, func(acl *gumble.ACL) bool {
				b.AddOutputLine(describePerson(acl, userID, name))
				return false
			})
			b.showOutputAfterInfoRequest()
		}})
		perms := []uiterm.TreeItem{}
		for _, p := range personPermissions {
			p := p
			choice := func(how, label string) adminItem {
				return adminItem{label: label, action: func() {
					b.withACL(ch, func(acl *gumble.ACL) bool {
						if !setPersonPermission(acl, userID, p.permission, how) {
							b.AddOutputLine(fmt.Sprintf("No change: that was already so for %s.", name))
							return false
						}
						switch how {
						case "allow":
							b.AddOutputLine(fmt.Sprintf("%s may now %s in %s.", name, p.words, ch.Name))
						case "deny":
							b.AddOutputLine(fmt.Sprintf("%s may no longer %s in %s.", name, p.words, ch.Name))
						default:
							b.AddOutputLine(fmt.Sprintf("For %s, the channel's usual rules decide who may %s in %s.", name, p.words, ch.Name))
						}
						return true
					})
				}}
			}
			perms = append(perms, adminItem{label: strings.ToUpper(p.words[:1]) + p.words[1:], children: []uiterm.TreeItem{
				choice("allow", "Allow "+name+" to "+p.words),
				choice("deny", "Deny "+name+" to "+p.words),
				choice("default", "Let the channel's usual rules decide whether "+name+" may "+p.words),
			}})
		}
		items = append(items, adminItem{label: "Permissions for " + name + " in " + ch.Name, children: perms})
	}
	return items
}

// serverAdminItems: the list of server administrators, for whoever may
// see Root's access list.
func (b *Barnard) serverAdminItems() []uiterm.TreeItem {
	if b.Client == nil {
		return nil
	}
	root := b.rootChannel()
	if root == nil || !b.adminCanChannel(root, gumble.PermissionWrite) {
		return nil
	}
	return []uiterm.TreeItem{adminItem{label: "List server administrators", action: func() {
		b.withACL(root, func(acl *gumble.ACL) bool {
			g := groupByName(acl, adminGroup)
			names := []string{}
			if g != nil {
				for id, user := range g.UsersAdd {
					if _, out := g.UsersRemove[id]; out {
						continue
					}
					if user.Name != "" {
						names = append(names, user.Name)
					} else {
						names = append(names, fmt.Sprintf("registered number %d", id))
					}
				}
			}
			sort.Strings(names)
			if len(names) == 0 {
				b.AddOutputLine("Server administrators: none besides SuperUser.")
			} else {
				b.AddOutputLine(fmt.Sprintf("Server administrators (%d): %s.", len(names), strings.Join(names, ", ")))
			}
			return false
		})
		b.showOutputAfterInfoRequest()
	}}}
}
