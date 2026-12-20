//go:build windows

package main

// "Who is here": a standard tree view of the server's channels with the
// people in them. It is updated item by item, never cleared and filled
// again, so the screen reader's place in it is kept when people come and go.

import (
	"syscall"
	"unsafe"

	"git.stormux.org/storm/barnard/core"
	"git.stormux.org/storm/barnard/keys"
)

type treeView struct {
	a    *app
	hwnd HWND

	items    map[string]uintptr // key -> HTREEITEM
	nodes    map[string]*core.Node
	parents  map[string]string
	children map[string][]string
	keyOf    map[uintptr]string

	swallowChar bool
}

func newTreeView(a *app, h HWND) *treeView {
	t := &treeView{a: a, hwnd: h}
	t.reset()
	subclass(h, treeSubclassCallback, 2)
	return t
}

func (t *treeView) reset() {
	t.items = map[string]uintptr{}
	t.nodes = map[string]*core.Node{}
	t.parents = map[string]string{}
	t.children = map[string][]string{}
	t.keyOf = map[uintptr]string{}
}

func (t *treeView) selectedHandle() uintptr {
	return sendMessage(t.hwnd, TVM_GETNEXTITEM, TVGN_CARET, 0)
}

// selected is the channel or person the tree's cursor is on.
func (t *treeView) selected() *core.Node {
	if key, ok := t.keyOf[t.selectedHandle()]; ok {
		return t.nodes[key]
	}
	return nil
}

func (t *treeView) itemRect(r *RECT) {
	h := t.selectedHandle()
	*(*uintptr)(unsafe.Pointer(r)) = h
	if sendMessage(t.hwnd, TVM_GETITEMRECT, 1, uintptr(unsafe.Pointer(r))) == 0 {
		*r = RECT{}
	}
}

func (t *treeView) selectKey(key string) {
	if h, ok := t.items[key]; ok {
		sendMessage(t.hwnd, TVM_SELECTITEM, TVGN_CARET, h)
		sendMessage(t.hwnd, TVM_ENSUREVISIBLE, 0, h)
	}
}

// selectSelf puts the cursor on you.
func (t *treeView) selectSelf() {
	for key, n := range t.nodes {
		if n.IsUser && n.Self {
			t.selectKey(key)
			return
		}
	}
}

func (t *treeView) deleteKey(key string) {
	for _, child := range t.children[key] {
		t.forget(child)
	}
	if h, ok := t.items[key]; ok {
		sendMessage(t.hwnd, TVM_DELETEITEM, 0, h)
	}
	t.forget(key)
}

// forget drops a key and everything under it from the maps (the tree view
// deletes the items themselves with their parent).
func (t *treeView) forget(key string) {
	for _, child := range t.children[key] {
		t.forget(child)
	}
	if h, ok := t.items[key]; ok {
		delete(t.keyOf, h)
	}
	delete(t.items, key)
	delete(t.nodes, key)
	delete(t.parents, key)
	delete(t.children, key)
}

func (t *treeView) insert(n *core.Node, parent uintptr, after uintptr) uintptr {
	text := utf16(n.Text)
	ins := TVINSERTSTRUCTW{HParent: parent, HInsertAfter: after}
	ins.Item.Mask = TVIF_TEXT
	ins.Item.PszText = text
	h := sendMessage(t.hwnd, TVM_INSERTITEMW, 0, uintptr(unsafe.Pointer(&ins)))
	return h
}

func (t *treeView) setText(h uintptr, text string) {
	item := TVITEMW{Mask: TVIF_TEXT, HItem: h, PszText: utf16(text)}
	sendMessage(t.hwnd, TVM_SETITEMW, 0, uintptr(unsafe.Pointer(&item)))
}

// update makes the tree match root (nil: not connected, empty tree).
func (t *treeView) update(root *core.Node) {
	if root == nil {
		if len(t.items) > 0 {
			sendMessage(t.hwnd, TVM_DELETEITEM, 0, TVI_ROOT)
			t.reset()
		}
		return
	}
	selectedKey := t.keyOf[t.selectedHandle()]

	// Where everything should be.
	wantParent := map[string]string{}
	wantNodes := map[string]*core.Node{}
	var walk func(n *core.Node, parent string)
	walk = func(n *core.Node, parent string) {
		wantParent[n.Key()] = parent
		wantNodes[n.Key()] = n
		for _, c := range n.Children {
			walk(c, n.Key())
		}
	}
	walk(root, "")

	// Remove what is gone, and what moved (a person who changed channel).
	for key := range t.items {
		if _, still := t.items[key]; !still {
			continue // already removed with its parent
		}
		parent, want := wantParent[key]
		if !want || parent != t.parents[key] {
			t.deleteKey(key)
		}
	}

	// Add what is new, in order, and update texts.
	var place func(n *core.Node, parentHandle uintptr, parentKey string)
	place = func(n *core.Node, parentHandle uintptr, parentKey string) {
		key := n.Key()
		h, exists := t.items[key]
		if !exists {
			after := uintptr(TVI_FIRST)
			// after the nearest earlier sibling that is already there
			if parentKey != "" {
				siblings := wantNodes[parentKey].Children
				for _, s := range siblings {
					if s.Key() == key {
						break
					}
					if sh, ok := t.items[s.Key()]; ok {
						after = sh
					}
				}
			} else {
				after = TVI_LAST
			}
			if parentHandle == 0 {
				parentHandle = TVI_ROOT
			}
			h = t.insert(n, parentHandle, after)
			t.items[key] = h
			t.keyOf[h] = key
		} else if t.nodes[key] == nil || t.nodes[key].Text != n.Text {
			t.setText(h, n.Text)
		}
		t.nodes[key] = n
		t.parents[key] = parentKey
		kids := make([]string, 0, len(n.Children))
		for _, c := range n.Children {
			kids = append(kids, c.Key())
			place(c, h, key)
		}
		t.children[key] = kids
		if !exists && !n.IsUser {
			sendMessage(t.hwnd, TVM_EXPAND, TVE_EXPAND, h)
		}
	}
	place(root, 0, "")

	// A person who moved keeps the cursor on them.
	if selectedKey != "" {
		if _, ok := t.items[selectedKey]; ok && t.keyOf[t.selectedHandle()] != selectedKey {
			t.selectKey(selectedKey)
		}
	}
	if t.selectedHandle() == 0 {
		t.selectSelf()
	}
}

func noModifiers() bool {
	return !keyStateDown(VK_CONTROL) && !keyStateDown(VK_MENU) && !keyStateDown(VK_SHIFT)
}

// treeKey handles Barnard's keys on the tree. It returns true when the key
// was used.
func (t *treeView) treeKey(vk uint16) bool {
	n := t.selected()
	if n == nil || !noModifiers() {
		return false
	}
	h := t.a.s.Hotkeys
	is := func(name string) bool {
		k, err := keys.Parse(name)
		return err == nil && k.Mods == 0 && k.VK == vk
	}
	arrow := vk == VK_LEFT || vk == VK_RIGHT || vk == VK_UP || vk == VK_DOWN || vk == VK_BACK
	if !n.IsUser && arrow {
		// On channels the arrows and Backspace open, close and move, as
		// in every Windows tree.
		return false
	}
	switch {
	case is(h.VolumeUp):
		t.a.volume(0.1)
	case is(h.VolumeDown):
		t.a.volume(-0.1)
	case is(h.VolumeReset):
		t.a.resetVolume()
	case is(h.MuteToggle):
		t.a.muteForMe()
	default:
		return false
	}
	return true
}

var treeSubclassCallback = syscall.NewCallback(func(hwnd HWND, msg uint32, wparam, lparam, id, data uintptr) uintptr {
	t := theApp.tree
	switch msg {
	case WM_KEYDOWN:
		if t != nil && t.treeKey(uint16(wparam)) {
			t.swallowChar = true
			return 0
		}
		t.swallowChar = false
	case WM_CHAR:
		if t != nil && t.swallowChar {
			// The letter key was a Barnard key: no type-ahead search.
			t.swallowChar = false
			return 0
		}
	}
	r, _, _ := pDefSubclassProc.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
})
