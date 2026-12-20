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

	"git.stormux.org/storm/barnard/aclutil"
	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/uiterm"
)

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
					if !aclutil.SetGroupMember(acl, aclutil.AdminGroup, userID, true) {
						b.AddOutputLine(name + " is already a server administrator.")
						return false
					}
					b.AddOutputLine(name + " is now a server administrator: they can run every channel.")
					return true
				})
			}},
			adminItem{label: "Remove " + name + " as server administrator", action: func() {
				b.withACL(root, func(acl *gumble.ACL) bool {
					if !aclutil.SetGroupMember(acl, aclutil.AdminGroup, userID, false) {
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
					if !aclutil.SetGroupMember(acl, aclutil.AdminGroup, userID, true) {
						b.AddOutputLine(name + " is already an administrator of " + ch.Name + ".")
						return false
					}
					b.AddOutputLine(name + " is now an administrator of " + ch.Name + ".")
					return true
				})
			}},
			adminItem{label: "Remove " + name + " as administrator of " + ch.Name, action: func() {
				b.withACL(ch, func(acl *gumble.ACL) bool {
					if !aclutil.SetGroupMember(acl, aclutil.AdminGroup, userID, false) {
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
				b.AddOutputLine(aclutil.DescribePerson(acl, userID, name))
				return false
			})
			b.showOutputAfterInfoRequest()
		}})
		perms := []uiterm.TreeItem{}
		for _, p := range aclutil.PersonPermissions {
			p := p
			choice := func(how, label string) adminItem {
				return adminItem{label: label, action: func() {
					b.withACL(ch, func(acl *gumble.ACL) bool {
						if !aclutil.SetPersonPermission(acl, userID, p.Permission, how) {
							b.AddOutputLine(fmt.Sprintf("No change: that was already so for %s.", name))
							return false
						}
						switch how {
						case "allow":
							b.AddOutputLine(fmt.Sprintf("%s may now %s in %s.", name, p.Words, ch.Name))
						case "deny":
							b.AddOutputLine(fmt.Sprintf("%s may no longer %s in %s.", name, p.Words, ch.Name))
						default:
							b.AddOutputLine(fmt.Sprintf("For %s, the channel's usual rules decide who may %s in %s.", name, p.Words, ch.Name))
						}
						return true
					})
				}}
			}
			perms = append(perms, adminItem{label: strings.ToUpper(p.Words[:1]) + p.Words[1:], children: []uiterm.TreeItem{
				choice("allow", "Allow "+name+" to "+p.Words),
				choice("deny", "Deny "+name+" to "+p.Words),
				choice("default", "Let the channel's usual rules decide whether "+name+" may "+p.Words),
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
			g := aclutil.GroupByName(acl, aclutil.AdminGroup)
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
