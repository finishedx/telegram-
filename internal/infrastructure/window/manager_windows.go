//go:build windows

package window

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type Handle uintptr

const (
	setWindowPositionNoSize     = 0x0001
	setWindowPositionNoZOrder   = 0x0004
	setWindowPositionShowWindow = 0x0040
	getWindowOwner              = 4
	showWindowNormal            = 5
	showWindowRestore           = 9
	windowStyleIndex            = -16
	windowExtendedStyleIndex    = -20
	windowStyleChild            = 0x40000000
	windowStyleThickFrame       = 0x00040000
	windowExtendedStyleTool     = 0x00000080
	windowExtendedStyleApp      = 0x00040000
)

var (
	user32Library                = windows.NewLazySystemDLL("user32.dll")
	enumerateWindowsProcedure    = user32Library.NewProc("EnumWindows")
	getWindowProcessIDProcedure  = user32Library.NewProc("GetWindowThreadProcessId")
	isWindowVisibleProcedure     = user32Library.NewProc("IsWindowVisible")
	getWindowTextLengthProcedure = user32Library.NewProc("GetWindowTextLengthW")
	getWindowLongProcedure       = user32Library.NewProc("GetWindowLongW")
	getClassNameProcedure        = user32Library.NewProc("GetClassNameW")
	setWindowPositionProcedure   = user32Library.NewProc("SetWindowPos")
	getWindowProcedure           = user32Library.NewProc("GetWindow")
	isWindowProcedure            = user32Library.NewProc("IsWindow")
	isIconicProcedure            = user32Library.NewProc("IsIconic")
	showWindowAsyncProcedure     = user32Library.NewProc("ShowWindowAsync")
	setForegroundWindowProcedure = user32Library.NewProc("SetForegroundWindow")
	processWindowCallback        = syscall.NewCallback(collectProcessWindow)
	activeWindowSearches         sync.Map
	nextWindowSearchID           atomic.Uintptr
)

type WindowsManager struct{}

type windowInformation struct {
	handle        Handle
	owner         Handle
	visible       bool
	ownerVisible  bool
	hasTitle      bool
	style         uint32
	extendedStyle uint32
	className     string
}

type processWindowSearch struct {
	processID uint32
	windows   []windowInformation
}

func NewWindowsManager() *WindowsManager {
	return &WindowsManager{}
}

func (manager *WindowsManager) WaitForMainWindow(contextValue context.Context, processID uint32) (Handle, error) {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	timeoutTimer := time.NewTimer(10 * time.Second)
	defer timeoutTimer.Stop()
	timeoutReached := false

	for {
		if cancellationError := contextValue.Err(); cancellationError != nil {
			return 0, cancellationError
		}
		windowHandle, candidates, findError := findMainWindow(processID)
		if findError != nil {
			return 0, findError
		}
		if windowHandle != 0 {
			return windowHandle, nil
		}
		if timeoutReached {
			return 0, fmt.Errorf("timed out waiting for Telegram window (pid=%d, windows=%s)", processID, describeWindows(candidates))
		}

		select {
		case <-contextValue.Done():
			return 0, contextValue.Err()
		case <-timeoutTimer.C:
			// Take one final snapshot instead of reporting a stale pre-deadline result.
			timeoutReached = true
		case <-ticker.C:
		}
	}
}

func (manager *WindowsManager) ActivateWindow(windowHandle Handle) error {
	validWindow, _, _ := isWindowProcedure.Call(uintptr(windowHandle))
	if validWindow == 0 {
		return errors.New("Telegram window no longer exists; refresh the process list")
	}
	showCommand := uintptr(showWindowNormal)
	minimized, _, _ := isIconicProcedure.Call(uintptr(windowHandle))
	if minimized != 0 {
		showCommand = showWindowRestore
	}
	// Avoid waiting synchronously on another application's UI thread.
	showResult, _, _ := showWindowAsyncProcedure.Call(uintptr(windowHandle), showCommand)
	if showResult == 0 {
		return errors.New("could not request Telegram window restoration")
	}
	foregroundResult, _, _ := setForegroundWindowProcedure.Call(uintptr(windowHandle))
	if foregroundResult == 0 {
		return errors.New("requested Telegram window restoration, but Windows refused foreground activation; select it from the taskbar")
	}
	return nil
}

func (manager *WindowsManager) MoveWindow(windowHandle Handle, horizontalPosition int, verticalPosition int) error {
	result, _, callError := setWindowPositionProcedure.Call(
		uintptr(windowHandle),
		0,
		uintptr(horizontalPosition),
		uintptr(verticalPosition),
		0,
		0,
		setWindowPositionNoSize|setWindowPositionNoZOrder|setWindowPositionShowWindow,
	)
	if result == 0 {
		return fmt.Errorf("move Telegram window: %w", callError)
	}
	return nil
}

func findMainWindow(processID uint32) (Handle, []windowInformation, error) {
	search := &processWindowSearch{processID: processID}
	searchID := nextWindowSearchID.Add(1)
	activeWindowSearches.Store(searchID, search)
	defer activeWindowSearches.Delete(searchID)

	// NewCallback allocations are never freed; reuse one callback across all polls.
	result, _, callError := enumerateWindowsProcedure.Call(processWindowCallback, searchID)
	if result == 0 {
		if callError == nil || errors.Is(callError, windows.ERROR_SUCCESS) {
			return 0, nil, errors.New("enumerate windows failed")
		}
		return 0, nil, fmt.Errorf("enumerate windows: %w", callError)
	}
	var selectedWindow Handle
	highestPriority := 0
	for _, candidate := range search.windows {
		if priority := rankMainWindow(candidate); priority > highestPriority {
			selectedWindow = candidate.handle
			highestPriority = priority
		}
	}
	return selectedWindow, search.windows, nil
}

func collectProcessWindow(windowHandle uintptr, searchID uintptr) uintptr {
	searchValue, found := activeWindowSearches.Load(searchID)
	if !found {
		return 0
	}
	search := searchValue.(*processWindowSearch)
	var windowProcessID uint32
	threadID, _, _ := getWindowProcessIDProcedure.Call(windowHandle, uintptr(unsafe.Pointer(&windowProcessID)))
	if threadID == 0 || windowProcessID != search.processID {
		return 1
	}

	ownerWindow, _, _ := getWindowProcedure.Call(windowHandle, getWindowOwner)
	visibleResult, _, _ := isWindowVisibleProcedure.Call(windowHandle)
	ownerVisibleResult, _, _ := isWindowVisibleProcedure.Call(ownerWindow)
	textLength, _, _ := getWindowTextLengthProcedure.Call(windowHandle)
	var classNameBuffer [256]uint16
	getClassNameProcedure.Call(windowHandle, uintptr(unsafe.Pointer(&classNameBuffer[0])), uintptr(len(classNameBuffer)))
	search.windows = append(search.windows, windowInformation{
		handle:        Handle(windowHandle),
		owner:         Handle(ownerWindow),
		visible:       visibleResult != 0,
		ownerVisible:  ownerVisibleResult != 0,
		hasTitle:      textLength != 0,
		style:         readWindowStyle(windowHandle, windowStyleIndex),
		extendedStyle: readWindowStyle(windowHandle, windowExtendedStyleIndex),
		className:     windows.UTF16ToString(classNameBuffer[:]),
	})
	return 1
}

func readWindowStyle(windowHandle uintptr, styleIndex int32) uint32 {
	style, _, _ := getWindowLongProcedure.Call(windowHandle, uintptr(styleIndex))
	return uint32(style)
}

func rankMainWindow(candidate windowInformation) int {
	if candidate.style&windowStyleChild != 0 || candidate.extendedStyle&windowExtendedStyleTool != 0 {
		return 0
	}
	isApplicationWindow := candidate.extendedStyle&windowExtendedStyleApp != 0
	isResizableWindow := candidate.style&windowStyleThickFrame != 0
	// An application window can have a hidden framework owner. Ordinary dialogs
	// owned by a visible window are not substitutes for the main window.
	if candidate.owner != 0 && !isApplicationWindow && (!isResizableWindow || candidate.ownerVisible) {
		return 0
	}
	if !candidate.hasTitle && !isApplicationWindow && !isResizableWindow {
		return 0
	}

	priority := 1
	if isResizableWindow {
		priority = 2
	}
	if isApplicationWindow {
		priority = 3
	}
	// Prefer visible candidates; hidden main windows remain eligible for tray restoration.
	if candidate.visible {
		priority += 3
	}
	return priority
}

func describeWindows(candidates []windowInformation) string {
	if len(candidates) == 0 {
		return "none"
	}
	const maximumDetails = 8
	details := make([]string, 0, min(len(candidates), maximumDetails)+1)
	for candidateIndex, candidate := range candidates {
		if candidateIndex == maximumDetails {
			details = append(details, fmt.Sprintf("%d more", len(candidates)-maximumDetails))
			break
		}
		// Do not log titles: Telegram titles can contain account or conversation names.
		details = append(details, fmt.Sprintf("{handle=%#x class=%q visible=%t owner=%#x owner_visible=%t has_title=%t style=%#x extended_style=%#x}",
			candidate.handle, candidate.className, candidate.visible, candidate.owner, candidate.ownerVisible,
			candidate.hasTitle, candidate.style, candidate.extendedStyle))
	}
	return "[" + strings.Join(details, ", ") + "]"
}
