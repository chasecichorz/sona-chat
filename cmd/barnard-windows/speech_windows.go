//go:build windows

package main

// Spoken announcements. Barnard on Linux speaks its events through
// speech-dispatcher; on Windows the screen reader does it:
//
//  1. NVDA, through NVDA's own controller client (nvdaControllerClient.dll
//     next to Barnard.exe), when NVDA is running. This is the most
//     reliable way to make NVDA speak.
//  2. Otherwise a UI Automation notification (UiaRaiseNotificationEvent,
//     Windows 10 1709 and newer), which Narrator and JAWS read.
//
// Every announcement is in the chat history as well, so nothing is lost
// when neither works.

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	notificationKindOther              = 4
	notificationProcessingAll          = 2
	notificationProcessingImportantAll = 0
)

type speaker struct {
	hwnd         HWND
	nvdaRunning  *windows.Proc
	nvdaSpeak    *windows.Proc
	uiaAvailable bool
	// lastMethod is how the last announcement went: "nvda", "uia" or "none".
	lastMethod string
}

func newSpeaker(hwnd HWND) *speaker {
	s := &speaker{hwnd: hwnd}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for _, name := range []string{"nvdaControllerClient.dll", "nvdaControllerClient64.dll"} {
			path := filepath.Join(dir, name)
			if _, err := os.Stat(path); err != nil {
				continue
			}
			dll, err := windows.LoadDLL(path)
			if err != nil {
				continue
			}
			running, err1 := dll.FindProc("nvdaController_testIfRunning")
			speak, err2 := dll.FindProc("nvdaController_speakText")
			if err1 == nil && err2 == nil {
				s.nvdaRunning, s.nvdaSpeak = running, speak
				break
			}
		}
	}
	s.uiaAvailable = pUiaHostProviderFromHwnd.Find() == nil && pUiaRaiseNotificationEvent.Find() == nil
	return s
}

// say asks the screen reader to read text. important ones (private messages)
// are never dropped by the screen reader.
func (s *speaker) say(text string, important bool) {
	if text == "" {
		return
	}
	if s.nvdaRunning != nil {
		if r, _, _ := s.nvdaRunning.Call(); r == 0 {
			s.nvdaSpeak.Call(uintptr(unsafe.Pointer(utf16(text))))
			s.lastMethod = "nvda"
			return
		}
	}
	if s.uiaAvailable && s.raiseUIA(text, important) {
		s.lastMethod = "uia"
		return
	}
	s.lastMethod = "none"
}

func (s *speaker) raiseUIA(text string, important bool) bool {
	var provider uintptr
	hr, _, _ := pUiaHostProviderFromHwnd.Call(s.hwnd, uintptr(unsafe.Pointer(&provider)))
	if int32(hr) < 0 || provider == 0 {
		return false
	}
	defer comRelease(provider)
	display := sysAllocString(text)
	activity := sysAllocString("Sona Chat")
	defer pSysFreeString.Call(display)
	defer pSysFreeString.Call(activity)
	processing := uintptr(notificationProcessingAll)
	if important {
		processing = notificationProcessingImportantAll
	}
	hr, _, _ = pUiaRaiseNotificationEvent.Call(provider, notificationKindOther, processing, display, activity)
	return int32(hr) >= 0
}

func sysAllocString(s string) uintptr {
	p, _ := syscall.UTF16PtrFromString(s)
	r, _, _ := pSysAllocString.Call(uintptr(unsafe.Pointer(p)))
	return r
}

// comRelease calls IUnknown::Release on a COM object.
func comRelease(obj uintptr) {
	vtbl := *(*[3]uintptr)(unsafe.Pointer(*(*uintptr)(unsafe.Pointer(obj))))
	syscall.SyscallN(vtbl[2], obj)
}
