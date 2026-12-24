//go:build windows

package main

// Plain Win32: the few functions, messages and structures Barnard's window
// uses, called through golang.org/x/sys/windows. No GUI toolkit: the
// window is a standard dialog with standard controls.

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	comctl32 = windows.NewLazySystemDLL("comctl32.dll")
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	oleaut32 = windows.NewLazySystemDLL("oleaut32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	oleacc   = windows.NewLazySystemDLL("oleacc.dll")
	uiacore  = windows.NewLazySystemDLL("uiautomationcore.dll")

	pCreateDialogParamW         = user32.NewProc("CreateDialogParamW")
	pDialogBoxParamW            = user32.NewProc("DialogBoxParamW")
	pEndDialog                  = user32.NewProc("EndDialog")
	pGetDlgItem                 = user32.NewProc("GetDlgItem")
	pSendMessageW               = user32.NewProc("SendMessageW")
	pPostMessageW               = user32.NewProc("PostMessageW")
	pSetWindowTextW             = user32.NewProc("SetWindowTextW")
	pGetWindowTextW             = user32.NewProc("GetWindowTextW")
	pGetWindowTextLengthW       = user32.NewProc("GetWindowTextLengthW")
	pGetMessageW                = user32.NewProc("GetMessageW")
	pTranslateMessage           = user32.NewProc("TranslateMessage")
	pDispatchMessageW           = user32.NewProc("DispatchMessageW")
	pIsDialogMessageW           = user32.NewProc("IsDialogMessageW")
	pTranslateAcceleratorW      = user32.NewProc("TranslateAcceleratorW")
	pCreateAcceleratorTableW    = user32.NewProc("CreateAcceleratorTableW")
	pDestroyAcceleratorTable    = user32.NewProc("DestroyAcceleratorTable")
	pShowWindow                 = user32.NewProc("ShowWindow")
	pSetFocus                   = user32.NewProc("SetFocus")
	pGetFocus                   = user32.NewProc("GetFocus")
	pMessageBoxW                = user32.NewProc("MessageBoxW")
	pPostQuitMessage            = user32.NewProc("PostQuitMessage")
	pDestroyWindow              = user32.NewProc("DestroyWindow")
	pMoveWindow                 = user32.NewProc("MoveWindow")
	pGetClientRect              = user32.NewProc("GetClientRect")
	pMapDialogRect              = user32.NewProc("MapDialogRect")
	pEnableWindow               = user32.NewProc("EnableWindow")
	pGetMenu                    = user32.NewProc("GetMenu")
	pCheckMenuItem              = user32.NewProc("CheckMenuItem")
	pEnableMenuItem             = user32.NewProc("EnableMenuItem")
	pModifyMenuW                = user32.NewProc("ModifyMenuW")
	pGetMenuStringW             = user32.NewProc("GetMenuStringW")
	pCreatePopupMenu            = user32.NewProc("CreatePopupMenu")
	pAppendMenuW                = user32.NewProc("AppendMenuW")
	pTrackPopupMenu             = user32.NewProc("TrackPopupMenu")
	pDestroyMenu                = user32.NewProc("DestroyMenu")
	pClientToScreen             = user32.NewProc("ClientToScreen")
	pGetWindowRect              = user32.NewProc("GetWindowRect")
	pRegisterHotKey             = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey           = user32.NewProc("UnregisterHotKey")
	pSetWindowsHookExW          = user32.NewProc("SetWindowsHookExW")
	pUnhookWindowsHookEx        = user32.NewProc("UnhookWindowsHookEx")
	pCallNextHookEx             = user32.NewProc("CallNextHookEx")
	pGetAsyncKeyState           = user32.NewProc("GetAsyncKeyState")
	pGetKeyState                = user32.NewProc("GetKeyState")
	pSetForegroundWindow        = user32.NewProc("SetForegroundWindow")
	pEnumChildWindows           = user32.NewProc("EnumChildWindows")
	pGetClassNameW              = user32.NewProc("GetClassNameW")
	pGetDlgCtrlID               = user32.NewProc("GetDlgCtrlID")
	pIsWindowVisible            = user32.NewProc("IsWindowVisible")
	pGetWindowLongPtrW          = user32.NewProc("GetWindowLongPtrW")
	pLoadIconW                  = user32.NewProc("LoadIconW")
	pGetKeyNameTextW            = user32.NewProc("GetKeyNameTextW")
	pMapVirtualKeyW             = user32.NewProc("MapVirtualKeyW")
	pCheckRadioButton           = user32.NewProc("CheckRadioButton")
	pIsDlgButtonChecked         = user32.NewProc("IsDlgButtonChecked")
	pCheckDlgButton             = user32.NewProc("CheckDlgButton")
	pSetWindowSubclass          = comctl32.NewProc("SetWindowSubclass")
	pDefSubclassProc            = comctl32.NewProc("DefSubclassProc")
	pInitCommonControlsEx       = comctl32.NewProc("InitCommonControlsEx")
	pGetOpenFileNameW           = comdlg32.NewProc("GetOpenFileNameW")
	pGetModuleHandleW           = kernel32.NewProc("GetModuleHandleW")
	pSysAllocString             = oleaut32.NewProc("SysAllocString")
	pSysFreeString              = oleaut32.NewProc("SysFreeString")
	pCoInitializeEx             = ole32.NewProc("CoInitializeEx")
	pAccessibleObjectFromWindow = oleacc.NewProc("AccessibleObjectFromWindow")
	pUiaHostProviderFromHwnd    = uiacore.NewProc("UiaHostProviderFromHwnd")
	pUiaRaiseNotificationEvent  = uiacore.NewProc("UiaRaiseNotificationEvent")
)

type HWND = uintptr

const (
	WM_INITDIALOG    = 0x0110
	WM_COMMAND       = 0x0111
	WM_SYSCOMMAND    = 0x0112
	WM_CLOSE         = 0x0010
	WM_DESTROY       = 0x0002
	WM_SIZE          = 0x0005
	WM_SETFOCUS      = 0x0007
	WM_KEYDOWN       = 0x0100
	WM_KEYUP         = 0x0101
	WM_CHAR          = 0x0102
	WM_SYSKEYDOWN    = 0x0104
	WM_SYSKEYUP      = 0x0105
	WM_NOTIFY        = 0x004E
	WM_CONTEXTMENU   = 0x007B
	WM_GETDLGCODE    = 0x0087
	WM_HOTKEY        = 0x0312
	WM_APP           = 0x8000
	WM_SETREDRAW     = 0x000B
	WM_GETMINMAXINFO = 0x0024
	WM_ACTIVATE      = 0x0006
	WM_NEXTDLGCTL    = 0x0028
	WM_SETICON       = 0x0080

	DLGC_HASSETSEL = 0x0008

	IDOK     = 1
	IDCANCEL = 2
	IDYES    = 6
	IDNO     = 7

	SW_SHOW = 5

	MB_OK              = 0x0
	MB_YESNO           = 0x4
	MB_ICONINFORMATION = 0x40
	MB_ICONWARNING     = 0x30
	MB_ICONQUESTION    = 0x20
	MB_ICONERROR       = 0x10
	MB_DEFBUTTON2      = 0x100

	MF_BYCOMMAND  = 0x0
	MF_STRING     = 0x0
	MF_SEPARATOR  = 0x800
	MF_POPUP      = 0x10
	MF_CHECKED    = 0x8
	MF_UNCHECKED  = 0x0
	MF_GRAYED     = 0x1
	MF_ENABLED    = 0x0
	TPM_RETURNCMD = 0x0100
	TPM_LEFTALIGN = 0x0000

	BM_GETCHECK = 0x00F0
	BM_SETCHECK = 0x00F1
	BST_CHECKED = 1

	// The monitor volume's trackbar (a slider).
	WM_HSCROLL       = 0x0114
	TBM_GETPOS       = 0x0400
	TBM_SETPOS       = 0x0405
	TBM_SETRANGE     = 0x0406
	TBM_SETPAGESIZE  = 0x0415
	TBM_SETLINESIZE  = 0x0417
	TB_ENDTRACK      = 8

	EM_SETSEL          = 0x00B1
	EM_GETSEL          = 0x00B0
	EM_REPLACESEL      = 0x00C2
	EM_SCROLLCARET     = 0x00B7
	EM_SETLIMITTEXT    = 0x00C5
	EM_SETPASSWORDCHAR = 0x00CC
	EM_GETLINECOUNT    = 0x00BA

	LB_ADDSTRING    = 0x0180
	LB_RESETCONTENT = 0x0184
	LB_GETCURSEL    = 0x0188
	LB_SETCURSEL    = 0x0186
	LB_GETCOUNT     = 0x018B
	LBN_DBLCLK      = 2

	CB_ADDSTRING    = 0x0143
	CB_GETCURSEL    = 0x0147
	CB_SETCURSEL    = 0x014E
	CB_RESETCONTENT = 0x014B

	HKM_SETHOTKEY   = 0x0401
	HKM_GETHOTKEY   = 0x0402
	HOTKEYF_SHIFT   = 0x01
	HOTKEYF_CONTROL = 0x02
	HOTKEYF_ALT     = 0x04
	HOTKEYF_EXT     = 0x08

	FVIRTKEY = 0x01
	FSHIFT   = 0x04
	FCONTROL = 0x08
	FALT     = 0x10

	MOD_ALT      = 0x0001
	MOD_CONTROL  = 0x0002
	MOD_SHIFT    = 0x0004
	MOD_WIN      = 0x0008
	MOD_NOREPEAT = 0x4000

	WH_KEYBOARD_LL = 13
	HC_ACTION      = 0
	LLKHF_INJECTED = 0x10

	VK_BACK    = 0x08
	VK_TAB     = 0x09
	VK_RETURN  = 0x0D
	VK_SHIFT   = 0x10
	VK_CONTROL = 0x11
	VK_MENU    = 0x12
	VK_ESCAPE  = 0x1B
	VK_SPACE   = 0x20
	VK_LEFT    = 0x25
	VK_UP      = 0x26
	VK_RIGHT   = 0x27
	VK_DOWN    = 0x28
	VK_APPS    = 0x5D
	VK_F10     = 0x79
	VK_LWIN    = 0x5B
	VK_RWIN    = 0x5C

	ICC_TREEVIEW_CLASSES = 0x0002
	ICC_HOTKEY_CLASS     = 0x0040
	ICC_STANDARD_CLASSES = 0x4000
	ICC_WIN95_CLASSES    = 0x00FF

	// tree view
	TV_FIRST          = 0x1100
	TVM_INSERTITEMW   = TV_FIRST + 50
	TVM_DELETEITEM    = TV_FIRST + 1
	TVM_EXPAND        = TV_FIRST + 2
	TVM_GETITEMRECT   = TV_FIRST + 4
	TVM_GETNEXTITEM   = TV_FIRST + 10
	TVM_SELECTITEM    = TV_FIRST + 11
	TVM_GETITEMW      = TV_FIRST + 62
	TVM_SETITEMW      = TV_FIRST + 63
	TVM_ENSUREVISIBLE = TV_FIRST + 20
	TVE_EXPAND        = 0x0002
	TVGN_ROOT         = 0x0000
	TVGN_NEXT         = 0x0001
	TVGN_CHILD        = 0x0004
	TVGN_CARET        = 0x0009
	TVIF_TEXT         = 0x0001
	TVIF_PARAM        = 0x0004
	TVIF_STATE        = 0x0008
	TVIS_EXPANDED     = 0x0020
	TVI_ROOT          = ^uintptr(0x10000 - 1) // (HTREEITEM)-0x10000
	TVI_FIRST         = ^uintptr(0xFFFF - 1)  // (HTREEITEM)-0xFFFF
	TVI_LAST          = ^uintptr(0xFFFE - 1)  // (HTREEITEM)-0xFFFE

	NM_DBLCLK       = 0xFFFFFFFD // -3 as a UINT
	TVN_SELCHANGEDW = 0xFFFFFE3D // -451 as a UINT

	OFN_FILEMUSTEXIST = 0x00001000
	OFN_PATHMUSTEXIST = 0x00000800
	OFN_EXPLORER      = 0x00080000
	OFN_HIDEREADONLY  = 0x00000004
	OFN_NOCHANGEDIR   = 0x00000008

	GWL_STYLE = ^uintptr(16 - 1) // -16
)

type MSG struct {
	Hwnd    HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
	private uint32
}

type RECT struct{ Left, Top, Right, Bottom int32 }

type ACCEL struct {
	FVirt uint8
	_     uint8
	Key   uint16
	Cmd   uint16
}

type TVITEMW struct {
	Mask           uint32
	HItem          uintptr
	State          uint32
	StateMask      uint32
	PszText        *uint16
	CchTextMax     int32
	IImage         int32
	ISelectedImage int32
	CChildren      int32
	LParam         uintptr
}

type TVINSERTSTRUCTW struct {
	HParent      uintptr
	HInsertAfter uintptr
	Item         TVITEMW
	_            [24]byte // the rest of the TVITEMEXW union
}

type NMHDR struct {
	HwndFrom HWND
	IdFrom   uintptr
	Code     uint32
}

type KBDLLHOOKSTRUCT struct {
	VkCode      uint32
	ScanCode    uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

type INITCOMMONCONTROLSEX struct {
	Size uint32
	ICC  uint32
}

type OPENFILENAMEW struct {
	StructSize    uint32
	Owner         HWND
	Instance      uintptr
	Filter        *uint16
	CustomFilter  *uint16
	MaxCustFilter uint32
	FilterIndex   uint32
	File          *uint16
	MaxFile       uint32
	FileTitle     *uint16
	MaxFileTitle  uint32
	InitialDir    *uint16
	Title         *uint16
	Flags         uint32
	FileOffset    uint16
	FileExtension uint16
	DefExt        *uint16
	CustData      uintptr
	FnHook        uintptr
	TemplateName  *uint16
	PvReserved    uintptr
	DwReserved    uint32
	FlagsEx       uint32
}

func utf16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("?")
	}
	return p
}

func ptr(s string) uintptr { return uintptr(unsafe.Pointer(utf16(s))) }

func sendMessage(h HWND, msg uint32, w, l uintptr) uintptr {
	r, _, _ := pSendMessageW.Call(h, uintptr(msg), w, l)
	return r
}

func postMessage(h HWND, msg uint32, w, l uintptr) {
	pPostMessageW.Call(h, uintptr(msg), w, l)
}

func dlgItem(dlg HWND, id int) HWND {
	r, _, _ := pGetDlgItem.Call(dlg, uintptr(id))
	return r
}

func setText(h HWND, s string) { pSetWindowTextW.Call(h, ptr(s)) }

func getText(h HWND) string {
	n, _, _ := pGetWindowTextLengthW.Call(h)
	buf := make([]uint16, n+1)
	pGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func setFocus(h HWND) { pSetFocus.Call(h) }

func focused() HWND {
	r, _, _ := pGetFocus.Call()
	return r
}

// focusControl moves the focus in a dialog the way Tab does, so the dialog
// remembers it and the default button follows.
func focusControl(dlg, ctl HWND) {
	sendMessage(dlg, WM_NEXTDLGCTL, ctl, 1)
}

func messageBox(owner HWND, text, title string, flags uint32) int {
	r, _, _ := pMessageBoxW.Call(owner, ptr(text), ptr(title), uintptr(flags))
	return int(r)
}

func enable(h HWND, on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	pEnableWindow.Call(h, v)
}

func isChecked(dlg HWND, id int) bool {
	r, _, _ := pIsDlgButtonChecked.Call(dlg, uintptr(id))
	return r == BST_CHECKED
}

func setChecked(dlg HWND, id int, on bool) {
	v := uintptr(0)
	if on {
		v = BST_CHECKED
	}
	pCheckDlgButton.Call(dlg, uintptr(id), v)
}

func moduleHandle() uintptr {
	r, _, _ := pGetModuleHandleW.Call(0)
	return r
}

func loword(v uintptr) uint16 { return uint16(v & 0xFFFF) }
func hiword(v uintptr) uint16 { return uint16((v >> 16) & 0xFFFF) }

func className(h HWND) string {
	buf := make([]uint16, 256)
	pGetClassNameW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func keyDown(vk int) bool {
	r, _, _ := pGetAsyncKeyState.Call(uintptr(vk))
	return r&0x8000 != 0
}

func keyStateDown(vk int) bool {
	r, _, _ := pGetKeyState.Call(uintptr(vk))
	return r&0x8000 != 0
}
