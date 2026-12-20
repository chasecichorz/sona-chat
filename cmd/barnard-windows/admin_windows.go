package main

// admin_windows.go: the channel and people items of the context menu on
// the channels and people list (the Applications key or Shift+F10), as
// Barnard's actions menu has them on Linux: channel information and
// passwords, the order and links of channels, and roles and permissions
// for people. What they do is in core/admin.go; the server decides what
// is allowed, and says so when something isn't.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"git.stormux.org/storm/barnard/core"
)

const (
	cmdChannelInfo     = 3000
	cmdSetPassword     = 3001
	cmdRemovePassword  = 3002
	cmdSetPosition     = 3003
	cmdLink            = 3004
	cmdUnlink          = 3005
	cmdListAdmins      = 3006
	cmdRegister        = 3010
	cmdMakeServerAdmin = 3011
	cmdDropServerAdmin = 3012
	cmdMakeChanAdmin   = 3013
	cmdDropChanAdmin   = 3014
	cmdSayRoles        = 3015
	// cmdPermission + permission number * 3 + 0 allow, 1 deny, 2 default.
	cmdPermission = 3100
)

var permissionHow = []string{"allow", "deny", "default"}

// adminMenu adds the channel or person items to the context menu.
func (a *app) adminMenu(menu uintptr, n *core.Node) {
	item := func(m uintptr, id int, text string) { pAppendMenuW.Call(m, MF_STRING, uintptr(id), ptr(text)) }
	sub := func(m uintptr, text string) uintptr {
		s, _, _ := pCreatePopupMenu.Call()
		pAppendMenuW.Call(m, MF_POPUP, s, ptr(text))
		return s
	}
	pAppendMenuW.Call(menu, MF_SEPARATOR, 0, 0)
	if !n.IsUser {
		a.c.AskPermissions(n.ID)
		item(menu, cmdChannelInfo, "Channel &information")
		if a.c.CanChange(n.ID) {
			item(menu, cmdSetPassword, "Set channel pass&word...")
			item(menu, cmdRemovePassword, "&Remove channel password")
			item(menu, cmdSetPosition, "Set channel p&osition...")
		}
		if linked, other := a.c.LinkedWithMine(n.ID); other {
			if linked {
				item(menu, cmdUnlink, "&Unlink from my channel")
			} else {
				item(menu, cmdLink, "Lin&k with my channel")
			}
		}
		if n.ID == 0 && a.c.CanChange(0) {
			item(menu, cmdListAdmins, "List server &administrators")
		}
		return
	}
	chID, chName, ok := a.c.PersonChannel(n.ID)
	if !ok {
		return
	}
	a.c.AskPermissions(chID)
	canRoot, canHere := a.c.CanChange(0), a.c.CanChange(chID)
	if !canRoot && !canHere {
		return
	}
	name := n.Name
	roles := sub(menu, "Roles and permi&ssions")
	if !a.c.Registered(n.ID) {
		item(roles, cmdRegister, "&Register "+name+" (needed for roles)")
		return
	}
	if canRoot {
		item(roles, cmdMakeServerAdmin, "Make "+name+" a &server administrator")
		item(roles, cmdDropServerAdmin, "Remove "+name+" as server administrator")
	}
	if canHere && chID != 0 {
		item(roles, cmdMakeChanAdmin, "Make "+name+" &administrator of "+chName)
		item(roles, cmdDropChanAdmin, "Remove "+name+" as administrator of "+chName)
	}
	if canHere {
		item(roles, cmdSayRoles, "Say "+name+"'s roles and permissions in "+chName)
		perms := sub(roles, "&Permissions for "+name+" in "+chName)
		for i, words := range core.Permissions() {
			p := sub(perms, strings.ToUpper(words[:1])+words[1:])
			item(p, cmdPermission+i*3, "Allow "+name+" to "+words)
			item(p, cmdPermission+i*3+1, "Deny "+name+" to "+words)
			item(p, cmdPermission+i*3+2, "Let the channel's usual rules decide whether "+name+" may "+words)
		}
	}
}

// adminCommand runs a chosen item; false when the command isn't one.
func (a *app) adminCommand(n *core.Node, cmd int) bool {
	if cmd < cmdChannelInfo {
		return false
	}
	id := n.ID
	switch {
	case cmd == cmdChannelInfo:
		go a.c.ChannelInfo(id)
	case cmd == cmdSetPassword:
		if pw, ok := askText(a.hwnd, "Channel password", "New &password for "+n.Name+" (no spaces)", "&Set", true); ok {
			go a.c.SetChannelPassword(id, strings.TrimSpace(pw))
		}
	case cmd == cmdRemovePassword:
		go a.c.SetChannelPassword(id, "")
	case cmd == cmdSetPosition:
		if text, ok := askText(a.hwnd, "Channel position", "&Position for "+n.Name+" (lower numbers come first)", "&Set", false); ok {
			pos, err := strconv.ParseInt(strings.TrimSpace(text), 10, 32)
			if err != nil {
				a.Line("The channel position must be a whole number.", true)
			} else {
				go a.c.SetChannelPosition(id, int32(pos))
			}
		}
	case cmd == cmdLink:
		go a.c.SetLinked(id, true)
	case cmd == cmdUnlink:
		go a.c.SetLinked(id, false)
	case cmd == cmdListAdmins:
		go a.c.ListServerAdmins()
	case cmd == cmdRegister:
		go a.c.Register(id)
	case cmd == cmdMakeServerAdmin:
		go a.c.SetServerAdmin(id, true)
	case cmd == cmdDropServerAdmin:
		go a.c.SetServerAdmin(id, false)
	case cmd == cmdMakeChanAdmin:
		go a.c.SetChannelAdmin(id, true)
	case cmd == cmdDropChanAdmin:
		go a.c.SetChannelAdmin(id, false)
	case cmd == cmdSayRoles:
		go a.c.SayPerson(id)
	case cmd >= cmdPermission && cmd < cmdPermission+3*len(core.Permissions()):
		which, how := (cmd-cmdPermission)/3, permissionHow[(cmd-cmdPermission)%3]
		go a.c.SetPermission(id, which, how)
	default:
		return false
	}
	return true
}

// AskChannelPassword: refused at a password channel's door (core asks).
func (a *app) AskChannelPassword(channel string, wrong bool, answer func(string)) {
	a.post(func() {
		label := "&Password for " + channel
		if wrong {
			label = "That password was wrong. &Password for " + channel
		}
		a.addLine(time.Now(), fmt.Sprintf("%s has a password.", channel), true)
		pw, ok := askText(a.hwnd, "Channel password", label, "&Go in", true)
		if !ok {
			pw = ""
		}
		go answer(strings.TrimSpace(pw))
	})
}
