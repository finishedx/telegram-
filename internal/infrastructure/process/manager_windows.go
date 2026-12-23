//go:build windows

package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"telegram-launcher/internal/domain"
)

type WindowsManager struct{}

const (
	windowMessageClose        = 0x0010
	gracefulCloseTimeout      = 1500 * time.Millisecond
	forcedCloseTimeout        = 5 * time.Second
	processWaitPollInterval   = 100 * time.Millisecond
	continueWindowEnumeration = 1
)

var (
	user32Library               = windows.NewLazySystemDLL("user32.dll")
	enumerateWindowsProcedure   = user32Library.NewProc("EnumWindows")
	getWindowProcessIDProcedure = user32Library.NewProc("GetWindowThreadProcessId")
	postWindowMessageProcedure  = user32Library.NewProc("PostMessageW")
)

func NewWindowsManager() *WindowsManager {
	return &WindowsManager{}
}

func (manager *WindowsManager) Launch(contextValue context.Context, instance domain.TelegramInstance) (domain.RunningProcess, error) {
	if _, fileError := os.Stat(instance.ExecutablePath); fileError != nil {
		return domain.RunningProcess{}, fmt.Errorf("inspect executable: %w", fileError)
	}

	if cancellationError := contextValue.Err(); cancellationError != nil {
		return domain.RunningProcess{}, cancellationError
	}
	// Telegram must continue running after the launch task context is canceled.
	command := exec.Command(instance.ExecutablePath)
	command.Dir = instance.WorkingDirectory
	if startError := command.Start(); startError != nil {
		return domain.RunningProcess{}, fmt.Errorf("start Telegram: %w", startError)
	}
	defer command.Process.Release()

	processID := uint32(command.Process.Pid)
	creationTime, creationError := queryProcessCreationTime(processID)
	if creationError != nil {
		// Preserve an unknown identity instead of fabricating a creation time.
		// Window opening will require a refresh when this identity is incomplete.
		creationTime = time.Time{}
	}
	return domain.RunningProcess{
		Identity: domain.ProcessIdentity{
			ProcessID:      processID,
			CreationTime:   creationTime,
			ExecutablePath: instance.ExecutablePath,
		},
		FolderName:     instance.FolderName,
		ExecutablePath: instance.ExecutablePath,
		MarkStatus:     domain.MarkStatusNone,
	}, nil
}

func (manager *WindowsManager) ListTelegramProcesses(contextValue context.Context) ([]domain.RunningProcess, error) {
	snapshotHandle, snapshotError := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if snapshotError != nil {
		return nil, fmt.Errorf("create process snapshot: %w", snapshotError)
	}
	defer windows.CloseHandle(snapshotHandle)

	processEntry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	if firstError := windows.Process32First(snapshotHandle, &processEntry); firstError != nil {
		return nil, fmt.Errorf("read first process: %w", firstError)
	}

	var processes []domain.RunningProcess
	for {
		if cancellationError := contextValue.Err(); cancellationError != nil {
			return nil, cancellationError
		}
		processName := windows.UTF16ToString(processEntry.ExeFile[:])
		if strings.EqualFold(processName, "Telegram.exe") {
			processID := processEntry.ProcessID
			runningProcess, inspectError := inspectRunningProcess(processID)
			if inspectError == nil {
				processes = append(processes, runningProcess)
			} else if !errors.Is(inspectError, os.ErrProcessDone) && !processNoLongerExists(inspectError) {
				// An incomplete list must not be interpreted as permission to launch a duplicate.
				return nil, formatProcessAccessError("inspect Telegram process", inspectError)
			}
		}
		if nextError := windows.Process32Next(snapshotHandle, &processEntry); nextError != nil {
			if errors.Is(nextError, windows.ERROR_NO_MORE_FILES) {
				break
			}
			return nil, fmt.Errorf("read next process: %w", nextError)
		}
	}
	return processes, nil
}

func inspectRunningProcess(processID uint32) (domain.RunningProcess, error) {
	processHandle, openError := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, processID)
	if openError != nil {
		return domain.RunningProcess{}, openError
	}
	defer windows.CloseHandle(processHandle)

	executablePath, pathError := queryProcessExecutablePathFromHandle(processHandle)
	if pathError != nil {
		return domain.RunningProcess{}, pathError
	}
	if !strings.EqualFold(filepath.Base(executablePath), "Telegram.exe") {
		return domain.RunningProcess{}, os.ErrProcessDone
	}
	creationTime, creationError := queryProcessCreationTimeFromHandle(processHandle)
	if creationError != nil {
		return domain.RunningProcess{}, creationError
	}
	processExited, waitError := processHasExited(processHandle)
	if waitError != nil {
		return domain.RunningProcess{}, waitError
	}
	if processExited {
		return domain.RunningProcess{}, os.ErrProcessDone
	}
	return domain.RunningProcess{
		Identity: domain.ProcessIdentity{
			ProcessID:      processID,
			CreationTime:   creationTime,
			ExecutablePath: executablePath,
		},
		FolderName:     filepath.Base(filepath.Dir(executablePath)),
		ExecutablePath: executablePath,
		MarkStatus:     domain.MarkStatusNone,
	}, nil
}

func (manager *WindowsManager) VerifyRunning(contextValue context.Context, targetProcess domain.RunningProcess) error {
	if cancellationError := contextValue.Err(); cancellationError != nil {
		return cancellationError
	}
	if targetProcess.Identity.ProcessID == 0 || targetProcess.Identity.CreationTime.IsZero() || targetProcess.Identity.ExecutablePath == "" {
		return errors.New("incomplete process identity; refresh the process list before opening its window")
	}
	processHandle, openError := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, targetProcess.Identity.ProcessID)
	if openError != nil {
		return formatProcessAccessError("verify running Telegram; refresh the process list", openError)
	}
	defer windows.CloseHandle(processHandle)
	if verificationError := verifyProcessIdentity(processHandle, targetProcess); verificationError != nil {
		return verificationError
	}
	processExited, waitError := processHasExited(processHandle)
	if waitError != nil {
		return fmt.Errorf("check Telegram process state: %w", waitError)
	}
	if processExited {
		return fmt.Errorf("Telegram has exited; refresh the process list: %w", os.ErrProcessDone)
	}
	return nil
}

func (manager *WindowsManager) Terminate(contextValue context.Context, targetProcess domain.RunningProcess) error {
	if targetProcess.Identity.ProcessID == uint32(os.Getpid()) {
		return errors.New("refusing to terminate launcher process")
	}
	if targetProcess.Identity.ProcessID == 0 {
		return errors.New("refusing to terminate process with PID 0")
	}
	if cancellationError := contextValue.Err(); cancellationError != nil {
		return cancellationError
	}

	verificationHandle, openError := windows.OpenProcess(
		windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE,
		false,
		targetProcess.Identity.ProcessID,
	)
	if processNoLongerExists(openError) {
		return nil
	}
	if openError != nil {
		return formatProcessAccessError("open Telegram for verification", openError)
	}
	defer windows.CloseHandle(verificationHandle)

	if verificationError := verifyProcessIdentity(verificationHandle, targetProcess); verificationError != nil {
		return verificationError
	}

	postedWindowCount, gracefulCloseError := requestProcessWindowsClose(targetProcess.Identity.ProcessID)
	if postedWindowCount > 0 {
		processExited, waitError := waitForProcessExit(contextValue, verificationHandle, gracefulCloseTimeout)
		if waitError != nil {
			return fmt.Errorf("wait for Telegram to close normally: %w", waitError)
		}
		if processExited {
			return nil
		}
	} else {
		processExited, waitError := processHasExited(verificationHandle)
		if waitError != nil {
			return fmt.Errorf("check Telegram process state: %w", waitError)
		}
		if processExited {
			return nil
		}
	}

	forceHandle, forceOpenError := windows.OpenProcess(
		windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE,
		false,
		targetProcess.Identity.ProcessID,
	)
	if processNoLongerExists(forceOpenError) {
		return nil
	}
	if forceOpenError != nil {
		return combineCloseErrors(gracefulCloseError, formatProcessAccessError("open Telegram for forced termination", forceOpenError))
	}
	defer windows.CloseHandle(forceHandle)

	// Revalidate using the same handle that will be terminated. This closes the
	// small PID-reuse race between the normal-close attempt and forced shutdown.
	if verificationError := verifyProcessIdentity(forceHandle, targetProcess); verificationError != nil {
		return verificationError
	}
	if terminateError := windows.TerminateProcess(forceHandle, 1); terminateError != nil {
		return combineCloseErrors(gracefulCloseError, formatProcessAccessError("force terminate Telegram", terminateError))
	}

	processExited, waitError := waitForProcessExit(contextValue, forceHandle, forcedCloseTimeout)
	if waitError != nil {
		return fmt.Errorf("wait for forced Telegram termination: %w", waitError)
	}
	if !processExited {
		return errors.New("timed out waiting for Telegram to exit after forced termination")
	}
	return nil
}

func requestProcessWindowsClose(processID uint32) (int, error) {
	postedWindowCount := 0
	var firstPostError error
	windowEnumerationCallback := syscall.NewCallback(func(windowHandle uintptr, callbackParameter uintptr) uintptr {
		var windowProcessID uint32
		getWindowProcessIDProcedure.Call(windowHandle, uintptr(unsafe.Pointer(&windowProcessID)))
		if windowProcessID != processID {
			return continueWindowEnumeration
		}

		postResult, _, postError := postWindowMessageProcedure.Call(windowHandle, windowMessageClose, 0, 0)
		if postResult == 0 {
			if firstPostError == nil {
				firstPostError = normalizeWindowsCallError("post WM_CLOSE to Telegram window", postError)
			}
			return continueWindowEnumeration
		}
		postedWindowCount++
		return continueWindowEnumeration
	})

	enumerationResult, _, enumerationError := enumerateWindowsProcedure.Call(windowEnumerationCallback, 0)
	if enumerationResult == 0 {
		return postedWindowCount, normalizeWindowsCallError("enumerate Telegram windows", enumerationError)
	}
	return postedWindowCount, firstPostError
}

func verifyProcessIdentity(processHandle windows.Handle, targetProcess domain.RunningProcess) error {
	executablePath, pathError := queryProcessExecutablePathFromHandle(processHandle)
	if pathError != nil {
		return fmt.Errorf("verify process executable: %w", pathError)
	}
	if !strings.EqualFold(filepath.Base(executablePath), "Telegram.exe") {
		return errors.New("target process is no longer Telegram.exe")
	}
	if targetProcess.Identity.ExecutablePath != "" && !strings.EqualFold(filepath.Clean(executablePath), filepath.Clean(targetProcess.Identity.ExecutablePath)) {
		return errors.New("process executable path changed because the PID was reused")
	}

	creationTime, creationError := queryProcessCreationTimeFromHandle(processHandle)
	if creationError != nil {
		return fmt.Errorf("verify process creation time: %w", creationError)
	}
	if !targetProcess.Identity.CreationTime.IsZero() && !creationTime.Equal(targetProcess.Identity.CreationTime) {
		return errors.New("process identity changed because the PID was reused")
	}
	return nil
}

func waitForProcessExit(contextValue context.Context, processHandle windows.Handle, timeout time.Duration) (bool, error) {
	waitDeadline := time.Now().Add(timeout)
	for {
		if cancellationError := contextValue.Err(); cancellationError != nil {
			return false, cancellationError
		}
		processExited, waitError := processHasExited(processHandle)
		if waitError != nil || processExited {
			return processExited, waitError
		}
		if !time.Now().Before(waitDeadline) {
			return false, nil
		}

		remainingDuration := time.Until(waitDeadline)
		pollDuration := processWaitPollInterval
		if remainingDuration < pollDuration {
			pollDuration = remainingDuration
		}
		select {
		case <-contextValue.Done():
			return false, contextValue.Err()
		case <-time.After(pollDuration):
		}
	}
}

func processHasExited(processHandle windows.Handle) (bool, error) {
	waitResult, waitError := windows.WaitForSingleObject(processHandle, 0)
	if waitError != nil {
		return false, waitError
	}
	switch waitResult {
	case windows.WAIT_OBJECT_0:
		return true, nil
	case uint32(windows.WAIT_TIMEOUT):
		return false, nil
	default:
		return false, fmt.Errorf("unexpected process wait result: %d", waitResult)
	}
}

func processNoLongerExists(processError error) bool {
	return errors.Is(processError, windows.ERROR_INVALID_PARAMETER)
}

func formatProcessAccessError(operation string, processError error) error {
	if errors.Is(processError, windows.ERROR_ACCESS_DENIED) {
		return fmt.Errorf("%s: access denied; run the launcher with the same privilege level as Telegram: %w", operation, processError)
	}
	return fmt.Errorf("%s: %w", operation, processError)
}

func combineCloseErrors(gracefulCloseError error, forcedCloseError error) error {
	if gracefulCloseError == nil {
		return forcedCloseError
	}
	return fmt.Errorf("normal close failed (%v); forced close failed: %w", gracefulCloseError, forcedCloseError)
}

func normalizeWindowsCallError(operation string, callError error) error {
	if callError == nil || errors.Is(callError, windows.ERROR_SUCCESS) {
		return fmt.Errorf("%s: Windows API returned failure without an error code", operation)
	}
	return fmt.Errorf("%s: %w", operation, callError)
}

func queryProcessExecutablePath(processID uint32) (string, error) {
	processHandle, openError := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, processID)
	if openError != nil {
		return "", openError
	}
	defer windows.CloseHandle(processHandle)
	return queryProcessExecutablePathFromHandle(processHandle)
}

func queryProcessExecutablePathFromHandle(processHandle windows.Handle) (string, error) {
	buffer := make([]uint16, windows.MAX_LONG_PATH)
	bufferLength := uint32(len(buffer))
	if queryError := windows.QueryFullProcessImageName(processHandle, 0, &buffer[0], &bufferLength); queryError != nil {
		return "", queryError
	}
	return windows.UTF16ToString(buffer[:bufferLength]), nil
}

func queryProcessCreationTime(processID uint32) (time.Time, error) {
	processHandle, openError := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, processID)
	if openError != nil {
		return time.Time{}, openError
	}
	defer windows.CloseHandle(processHandle)
	return queryProcessCreationTimeFromHandle(processHandle)
}

func queryProcessCreationTimeFromHandle(processHandle windows.Handle) (time.Time, error) {
	var creationTime windows.Filetime
	var exitTime windows.Filetime
	var kernelTime windows.Filetime
	var userTime windows.Filetime
	if timesError := windows.GetProcessTimes(processHandle, &creationTime, &exitTime, &kernelTime, &userTime); timesError != nil {
		return time.Time{}, timesError
	}
	return time.Unix(0, creationTime.Nanoseconds()), nil
}
