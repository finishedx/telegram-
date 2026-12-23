//go:build windows

package window

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestFindMainWindowIncludesHiddenWindowAndPrefersVisible(testContext *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hiddenWindow := createTestWindow(testContext, 0, false)
	defer destroyTestWindow(hiddenWindow)
	ownedWindow := createTestWindow(testContext, hiddenWindow, false)
	defer destroyTestWindow(ownedWindow)

	windowHandle, _, findError := findMainWindow(uint32(os.Getpid()))
	if findError != nil || windowHandle != hiddenWindow {
		testContext.Fatalf("expected hidden unowned window %d, got %d: %v", hiddenWindow, windowHandle, findError)
	}

	visibleWindow := createTestWindow(testContext, 0, true)
	defer destroyTestWindow(visibleWindow)
	windowHandle, _, findError = findMainWindow(uint32(os.Getpid()))
	if findError != nil || windowHandle != visibleWindow {
		testContext.Fatalf("expected visible window %d to take priority, got %d: %v", visibleWindow, windowHandle, findError)
	}
}

func TestWaitForMainWindowHonorsCanceledContext(testContext *testing.T) {
	contextValue, cancelFunction := context.WithCancel(context.Background())
	cancelFunction()
	if _, waitError := NewWindowsManager().WaitForMainWindow(contextValue, uint32(os.Getpid())); !errors.Is(waitError, context.Canceled) {
		testContext.Fatalf("expected cancellation, got %v", waitError)
	}
}

func TestWaitForMainWindowAcceptsApplicationWindowStyles(testContext *testing.T) {
	for _, scenario := range []struct {
		name          string
		owned         bool
		visible       bool
		title         string
		style         uintptr
		extendedStyle uintptr
	}{
		{name: "visible owned app window", owned: true, visible: true, title: "Telegram", extendedStyle: 0x00040000},
		{name: "visible resizable window with hidden owner", owned: true, visible: true, title: "Telegram", style: 0x00040000},
		{name: "untitled resizable window", visible: true, style: 0x00040000},
		{name: "untitled owned app window", owned: true, visible: true, extendedStyle: 0x00040000},
		{name: "hidden owned app window", owned: true, title: "Telegram", extendedStyle: 0x00040000},
		{name: "hidden resizable window with hidden owner", owned: true, title: "Telegram", style: 0x00040000},
	} {
		testContext.Run(scenario.name, func(testContext *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()

			var ownerWindow Handle
			if scenario.owned {
				ownerWindow = createTestWindowWithOptions(testContext, testWindowOptions{extendedStyle: 0x00000080})
				defer destroyTestWindow(ownerWindow)
			}
			expectedWindow := createTestWindowWithOptions(testContext, testWindowOptions{
				ownerWindow: ownerWindow, visible: scenario.visible, title: scenario.title,
				style: scenario.style, extendedStyle: scenario.extendedStyle,
			})
			defer destroyTestWindow(expectedWindow)

			contextValue, cancelFunction := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancelFunction()
			windowHandle, waitError := NewWindowsManager().WaitForMainWindow(contextValue, uint32(os.Getpid()))
			if waitError != nil || windowHandle != expectedWindow {
				testContext.Fatalf("existing application window %d must not time out; got %d: %v", expectedWindow, windowHandle, waitError)
			}
		})
	}
}

func TestFindMainWindowSkipsToolWindowsAndOwnedDialogs(testContext *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	toolWindow := createTestWindowWithOptions(testContext, testWindowOptions{
		visible: true, title: "Telegram helper", extendedStyle: 0x00000080,
	})
	defer destroyTestWindow(toolWindow)
	windowHandle, candidates, findError := findMainWindow(uint32(os.Getpid()))
	if findError != nil || windowHandle != 0 {
		testContext.Fatalf("a tool window alone must not count as the main window; got %d: %v", windowHandle, findError)
	}
	diagnostics := describeWindows(candidates)
	if !strings.Contains(strings.ToLower(diagnostics), `class="static"`) || !strings.Contains(diagnostics, "has_title=true") || strings.Contains(diagnostics, "Telegram helper") {
		testContext.Fatalf("diagnostics must include window features but not title contents: %s", diagnostics)
	}

	mainWindow := createTestWindow(testContext, 0, true)
	defer destroyTestWindow(mainWindow)
	ownedDialog := createTestWindowWithOptions(testContext, testWindowOptions{
		ownerWindow: mainWindow, visible: true, title: "Telegram dialog", style: 0x00040000,
	})
	defer destroyTestWindow(ownedDialog)

	windowHandle, _, findError = findMainWindow(uint32(os.Getpid()))
	if findError != nil || windowHandle != mainWindow {
		testContext.Fatalf("expected main window %d, not a helper or dialog; got %d: %v", mainWindow, windowHandle, findError)
	}
	windowHandle, _, findError = findMainWindow(0)
	if findError != nil || windowHandle != 0 {
		testContext.Fatalf("must not borrow a window from another PID; got %d: %v", windowHandle, findError)
	}
}

func TestFindMainWindowPrefersHiddenApplicationWindowOverHelper(testContext *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	helperWindow := createTestWindow(testContext, 0, false)
	defer destroyTestWindow(helperWindow)
	mainWindow := createTestWindowWithOptions(testContext, testWindowOptions{
		ownerWindow: helperWindow, title: "Telegram", extendedStyle: 0x00040000,
	})
	defer destroyTestWindow(mainWindow)
	windowHandle, _, findError := findMainWindow(uint32(os.Getpid()))
	if findError != nil || windowHandle != mainWindow {
		testContext.Fatalf("expected hidden application window %d, not its helper; got %d: %v", mainWindow, windowHandle, findError)
	}
}

func TestActivateWindowRejectsInvalidHandle(testContext *testing.T) {
	if activationError := NewWindowsManager().ActivateWindow(0); activationError == nil {
		testContext.Fatal("an invalid window must not be reported as activated")
	}
}

func createTestWindow(testContext *testing.T, ownerWindow Handle, visible bool) Handle {
	testContext.Helper()
	return createTestWindowWithOptions(testContext, testWindowOptions{
		ownerWindow: ownerWindow, visible: visible, title: "Telegram launcher test window",
	})
}

type testWindowOptions struct {
	ownerWindow   Handle
	visible       bool
	title         string
	style         uintptr
	extendedStyle uintptr
}

func createTestWindowWithOptions(testContext *testing.T, options testWindowOptions) Handle {
	testContext.Helper()
	className, _ := windows.UTF16PtrFromString("STATIC")
	windowTitle, _ := windows.UTF16PtrFromString(options.title)
	windowStyle := uintptr(0x80000000) | options.style // WS_POPUP
	if options.visible {
		windowStyle |= 0x10000000 // WS_VISIBLE
	}
	windowHandle, _, createError := user32Library.NewProc("CreateWindowExW").Call(
		0x08000000|options.extendedStyle, // WS_EX_NOACTIVATE: do not steal user focus.
		uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(windowTitle)), windowStyle,
		0, 0, 1, 1, uintptr(options.ownerWindow), 0, 0, 0,
	)
	if windowHandle == 0 {
		testContext.Fatalf("create isolated test window: %v", createError)
	}
	return Handle(windowHandle)
}

func destroyTestWindow(windowHandle Handle) {
	user32Library.NewProc("DestroyWindow").Call(uintptr(windowHandle))
}
