package gumble

import (
	"git.stormux.org/storm/barnard/gumble/gumble/MumbleProto"
	"google.golang.org/protobuf/proto"
)

// ACL contains a list of ACLGroups and ACLRules linked to a channel.
type ACL struct {
	// The channel to which the ACL belongs.
	Channel *Channel
	// The ACL's groups.
	Groups []*ACLGroup
	// The ACL's rules.
	Rules []*ACLRule
	// Does the ACL inherits the parent channel's ACLs?
	Inherits bool
}

func (a *ACL) writeMessage(client *Client) error {
	// Only the channel's own groups and rules go back, as Mumble's own
	// client sends them. The server adds every rule it is sent to the
	// channel itself, so inherited ones sent back would be copied down
	// from the parent channel each time the list is saved. A group is
	// sent when it is the channel's own, or changes an inherited one.
	groups := make([]*MumbleProto.ACL_ChanGroup, 0, len(a.Groups))
	for _, group := range a.Groups {
		if group.Inherited && group.InheritUsers && group.Inheritable &&
			len(group.UsersAdd) == 0 && len(group.UsersRemove) == 0 {
			continue
		}
		g := &MumbleProto.ACL_ChanGroup{
			Name:        proto.String(group.Name),
			Inherit:     proto.Bool(group.InheritUsers),
			Inheritable: proto.Bool(group.Inheritable),
			Add:         make([]uint32, 0, len(group.UsersAdd)),
			Remove:      make([]uint32, 0, len(group.UsersRemove)),
		}
		for _, user := range group.UsersAdd {
			g.Add = append(g.Add, user.UserID)
		}
		for _, user := range group.UsersRemove {
			g.Remove = append(g.Remove, user.UserID)
		}
		groups = append(groups, g)
	}
	rules := make([]*MumbleProto.ACL_ChanACL, 0, len(a.Rules))
	for _, rule := range a.Rules {
		if rule.Inherited {
			continue
		}
		r := &MumbleProto.ACL_ChanACL{
			ApplyHere: proto.Bool(rule.AppliesCurrent),
			ApplySubs: proto.Bool(rule.AppliesChildren),
			Grant:     proto.Uint32(uint32(rule.Granted)),
			Deny:      proto.Uint32(uint32(rule.Denied)),
		}
		if rule.User != nil {
			r.UserId = proto.Uint32(rule.User.UserID)
		}
		if rule.Group != nil {
			r.Group = proto.String(rule.Group.Name)
		}
		rules = append(rules, r)
	}
	packet := MumbleProto.ACL{
		ChannelId:   proto.Uint32(a.Channel.ID),
		Groups:      groups,
		Acls:        rules,
		InheritAcls: proto.Bool(a.Inherits),
		Query:       proto.Bool(false),
	}
	return client.Conn.WriteProto(&packet)
}

// ACLUser is a registered user who is part of or can be part of an ACL group
// or rule.
type ACLUser struct {
	// The user ID of the user.
	UserID uint32
	// The name of the user.
	Name string
}

// ACLGroup is a named group of registered users which can be used in an
// ACLRule.
type ACLGroup struct {
	// The ACL group name.
	Name string
	// Is the group inherited from the parent channel's ACL?
	Inherited bool
	// Are group members are inherited from the parent channel's ACL?
	InheritUsers bool
	// Can the group be inherited by child channels?
	Inheritable bool
	// The users who are explicitly added to, explicitly removed from, and
	// inherited into the group.
	UsersAdd, UsersRemove, UsersInherited map[uint32]*ACLUser
}

// ACL group names that are built-in.
const (
	ACLGroupEveryone       = "all"
	ACLGroupAuthenticated  = "auth"
	ACLGroupInsideChannel  = "in"
	ACLGroupOutsideChannel = "out"
)

// ACLRule is a set of granted and denied permissions given to an ACLUser or
// ACLGroup.
type ACLRule struct {
	// Does the rule apply to the channel in which the rule is defined?
	AppliesCurrent bool
	// Does the rule apply to the children of the channel in which the rule is
	// defined?
	AppliesChildren bool
	// Is the rule inherited from the parent channel's ACL?
	Inherited bool

	// The permissions granted by the rule.
	Granted Permission
	// The permissions denied by the rule.
	Denied Permission

	// The ACL user the rule applies to. Can be nil.
	User *ACLUser
	// The ACL group the rule applies to. Can be nil.
	Group *ACLGroup
}
