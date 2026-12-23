package application

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"telegram-launcher/internal/domain"
	windowmanager "telegram-launcher/internal/infrastructure/window"
)

func TestOpenProcessWindowNeverLaunchesAnotherProcess(testContext *testing.T) {
	runningProcess := createTestRunningProcess()
	processManager := &fakeProcessManager{}
	windowManager := &fakeWindowManager{}
	applicationService := newTestApplication(processManager, windowManager)

	if openError := applicationService.OpenProcessWindow(context.Background(), runningProcess); openError != nil {
		testContext.Fatalf("open existing window: %v", openError)
	}
	if len(processManager.launchedInstances) != 0 {
		testContext.Fatal("opening a running process must never launch an executable")
	}
	if len(processManager.verifiedProcesses) != 2 || processManager.verifiedProcesses[0] != runningProcess || processManager.verifiedProcesses[1] != runningProcess {
		testContext.Fatal("expected the original identity to be verified before and after waiting")
	}
	if !reflect.DeepEqual(windowManager.waitedProcessIDs, []uint32{runningProcess.Identity.ProcessID}) || len(windowManager.activatedHandles) != 1 {
		testContext.Fatal("expected activation of the selected PID's window")
	}
}

func TestOpenProcessWindowDoesNotFallBackToLaunchOnFailure(testContext *testing.T) {
	expectedError := errors.New("process or window is unavailable")
	for _, scenario := range []struct {
		name                  string
		verificationFailure   int
		waitError             error
		activationError       error
		expectedWaitCount     int
		expectedActivateCount int
	}{
		{name: "stale process", verificationFailure: 1},
		{name: "process exits while waiting", verificationFailure: 2, expectedWaitCount: 1},
		{name: "no main window", waitError: expectedError, expectedWaitCount: 1},
		{name: "foreground denied", activationError: expectedError, expectedWaitCount: 1, expectedActivateCount: 1},
	} {
		testContext.Run(scenario.name, func(testContext *testing.T) {
			processManager := &fakeProcessManager{verificationFailure: scenario.verificationFailure, verificationError: expectedError}
			windowManager := &fakeWindowManager{waitError: scenario.waitError, activationError: scenario.activationError}
			applicationService := newTestApplication(processManager, windowManager)
			openError := applicationService.OpenProcessWindow(context.Background(), createTestRunningProcess())
			if !errors.Is(openError, expectedError) {
				testContext.Fatalf("expected original failure, got %v", openError)
			}
			if len(processManager.launchedInstances) != 0 || len(windowManager.waitedProcessIDs) != scenario.expectedWaitCount || len(windowManager.activatedHandles) != scenario.expectedActivateCount {
				testContext.Fatal("failed open continued to an unsafe operation")
			}
		})
	}
}

func TestLaunchSequentiallyReusesMatchingPathEvenWithoutOffset(testContext *testing.T) {
	instance := createLaunchTestInstance("AccountOne")
	runningProcess := createLaunchTestProcess(instance, 1234)
	runningProcess.ExecutablePath = strings.ToUpper(instance.WorkingDirectory + `\..\AccountOne\Telegram.exe`)
	processManager := &fakeProcessManager{processes: []domain.RunningProcess{runningProcess}}
	windowManager := &fakeWindowManager{}
	applicationService := newTestApplication(processManager, windowManager)

	results := applicationService.LaunchSequentially(context.Background(), []domain.TelegramInstance{instance}, domain.LaunchOptions{}, nil)
	if len(results) != 1 || !results[0].Reused || results[0].Error != nil || results[0].WindowError != nil || results[0].Process.Identity.ProcessID != 1234 {
		testContext.Fatalf("expected reuse of the existing process, got %+v", results)
	}
	if len(processManager.launchedInstances) != 0 || len(windowManager.activatedHandles) != 1 || len(windowManager.positions) != 0 {
		testContext.Fatal("zero offset should disable moving, not activation or process reuse")
	}
}

func TestLaunchSequentiallyDistinguishesSameFolderNamesByFullPath(testContext *testing.T) {
	instance := createLaunchTestInstance(filepath.Join("GroupOne", "Account"))
	otherInstance := createLaunchTestInstance(filepath.Join("GroupTwo", "Account"))
	processManager := &fakeProcessManager{processes: []domain.RunningProcess{createLaunchTestProcess(otherInstance, 1234)}}
	applicationService := newTestApplication(processManager, &fakeWindowManager{})
	results := applicationService.LaunchSequentially(context.Background(), []domain.TelegramInstance{instance, instance}, domain.LaunchOptions{}, nil)
	if len(results) != 2 || results[0].Reused || !results[1].Reused || len(processManager.launchedInstances) != 1 {
		testContext.Fatalf("expected one new launch followed by reuse, got %+v", results)
	}
	if processManager.launchedInstances[0].ExecutablePath != instance.ExecutablePath {
		testContext.Fatal("launched the wrong account directory")
	}
}

func TestLaunchSequentiallyReportsFailuresWithoutDuplicateFallback(testContext *testing.T) {
	expectedError := errors.New("operation failed")
	for _, scenario := range []struct {
		name           string
		alreadyRunning bool
		listError      error
		launchError    error
		windowError    error
		launchCount    int
	}{
		{name: "cannot inspect processes", listError: expectedError},
		{name: "launch fails", launchError: expectedError, launchCount: 1},
		{name: "existing window unavailable", alreadyRunning: true, windowError: expectedError},
		{name: "new process window unavailable", windowError: expectedError, launchCount: 1},
	} {
		testContext.Run(scenario.name, func(testContext *testing.T) {
			instance := createLaunchTestInstance("Account")
			processManager := &fakeProcessManager{listError: scenario.listError, launchError: scenario.launchError}
			if scenario.alreadyRunning {
				processManager.processes = []domain.RunningProcess{createLaunchTestProcess(instance, 1234)}
			}
			windowManager := &fakeWindowManager{waitError: scenario.windowError}
			results := newTestApplication(processManager, windowManager).LaunchSequentially(context.Background(), []domain.TelegramInstance{instance}, domain.LaunchOptions{}, nil)
			if len(results) != 1 || len(processManager.launchedInstances) != scenario.launchCount {
				testContext.Fatalf("unexpected launch result: %+v", results)
			}
			if scenario.windowError != nil {
				if results[0].Error != nil || !errors.Is(results[0].WindowError, expectedError) {
					testContext.Fatal("a window failure must remain distinct from a process launch failure")
				}
			} else if !errors.Is(results[0].Error, expectedError) || len(windowManager.waitedProcessIDs) != 0 {
				testContext.Fatal("a process failure must stop window operations")
			}
		})
	}
}

func TestLaunchSequentiallyPreservesOrderAndPositions(testContext *testing.T) {
	instances := []domain.TelegramInstance{createLaunchTestInstance("Second"), createLaunchTestInstance("First")}
	processManager := &fakeProcessManager{}
	windowManager := &fakeWindowManager{}
	results := newTestApplication(processManager, windowManager).LaunchSequentially(context.Background(), instances, domain.LaunchOptions{WindowOffset: 40}, nil)
	if len(results) != 2 || !reflect.DeepEqual(processManager.launchedInstances, instances) {
		testContext.Fatal("launch order differs from the supplied selection order")
	}
	if !reflect.DeepEqual(windowManager.positions, [][2]int{{100, 100}, {140, 140}}) {
		testContext.Fatalf("unexpected cascade positions: %v", windowManager.positions)
	}
}

func TestLaunchSequentiallyStopsDuringDelayAfterCancellation(testContext *testing.T) {
	contextValue, cancelFunction := context.WithCancel(context.Background())
	defer cancelFunction()
	processManager := &fakeProcessManager{}
	windowManager := &fakeWindowManager{afterActivation: cancelFunction}
	instances := []domain.TelegramInstance{createLaunchTestInstance("First"), createLaunchTestInstance("Second")}
	results := newTestApplication(processManager, windowManager).LaunchSequentially(contextValue, instances, domain.LaunchOptions{Delay: time.Hour}, nil)
	if len(results) != 1 || len(processManager.launchedInstances) != 1 {
		testContext.Fatal("cancellation must stop the next launch without undoing the first")
	}
}

func TestCanceledOperationsDoNotLaunchOrActivate(testContext *testing.T) {
	contextValue, cancelFunction := context.WithCancel(context.Background())
	cancelFunction()
	processManager := &fakeProcessManager{}
	windowManager := &fakeWindowManager{}
	applicationService := newTestApplication(processManager, windowManager)
	openError := applicationService.OpenProcessWindow(contextValue, createTestRunningProcess())
	if !errors.Is(openError, context.Canceled) {
		testContext.Fatalf("expected canceled window operation, got %v", openError)
	}
	results := applicationService.LaunchSequentially(contextValue, []domain.TelegramInstance{createLaunchTestInstance("Account")}, domain.LaunchOptions{}, nil)
	if len(results) != 0 || len(processManager.launchedInstances) != 0 || len(windowManager.waitedProcessIDs) != 0 || len(windowManager.activatedHandles) != 0 {
		testContext.Fatal("already canceled operations must not launch or interact with windows")
	}
}

func TestConcurrentLaunchRequestsReuseTheFirstProcess(testContext *testing.T) {
	processManager := &fakeProcessManager{}
	applicationService := newTestApplication(processManager, &fakeWindowManager{})
	instance := createLaunchTestInstance("Account")
	startSignal := make(chan struct{})
	var requests sync.WaitGroup
	for requestIndex := 0; requestIndex < 8; requestIndex++ {
		requests.Go(func() {
			<-startSignal
			applicationService.LaunchSequentially(context.Background(), []domain.TelegramInstance{instance}, domain.LaunchOptions{}, nil)
		})
	}
	close(startSignal)
	requests.Wait()
	if len(processManager.launchedInstances) != 1 {
		testContext.Fatalf("expected one launch across concurrent requests, got %d", len(processManager.launchedInstances))
	}
}

func TestTerminateProcessesSkipsProtectedIdentities(testContext *testing.T) {
	processManager := &fakeProcessManager{}
	applicationService := newTestApplication(processManager, &fakeWindowManager{})
	markedProcess := createLaunchTestProcess(createLaunchTestInstance("Marked"), 101)
	importantProcess := createLaunchTestProcess(createLaunchTestInstance("Important"), 102)
	unmarkedProcess := createLaunchTestProcess(createLaunchTestInstance("Unmarked"), 103)
	applicationService.SetMark(markedProcess, domain.MarkStatusMarked)
	applicationService.SetMark(importantProcess, domain.MarkStatusImportant)
	results := applicationService.TerminateProcesses(context.Background(), []domain.RunningProcess{markedProcess, importantProcess, unmarkedProcess}, func(string) {})
	if len(results) != 3 || !results[0].Protected || !results[1].Protected || results[2].Protected {
		testContext.Fatalf("unexpected protection results: %+v", results)
	}
	if !reflect.DeepEqual(processManager.terminatedProcesses, []domain.RunningProcess{unmarkedProcess}) {
		testContext.Fatal("protected processes must never reach the termination adapter")
	}
}

type fakeProcessManager struct {
	processes           []domain.RunningProcess
	launchedInstances   []domain.TelegramInstance
	verifiedProcesses   []domain.RunningProcess
	terminatedProcesses []domain.RunningProcess
	listError           error
	launchError         error
	verificationError   error
	verificationFailure int
}

func (manager *fakeProcessManager) Launch(contextValue context.Context, instance domain.TelegramInstance) (domain.RunningProcess, error) {
	if cancellationError := contextValue.Err(); cancellationError != nil {
		return domain.RunningProcess{}, cancellationError
	}
	manager.launchedInstances = append(manager.launchedInstances, instance)
	if manager.launchError != nil {
		return domain.RunningProcess{}, manager.launchError
	}
	runningProcess := createLaunchTestProcess(instance, uint32(2000+len(manager.launchedInstances)))
	manager.processes = append(manager.processes, runningProcess)
	return runningProcess, nil
}

func (manager *fakeProcessManager) ListTelegramProcesses(contextValue context.Context) ([]domain.RunningProcess, error) {
	if cancellationError := contextValue.Err(); cancellationError != nil {
		return nil, cancellationError
	}
	return append([]domain.RunningProcess(nil), manager.processes...), manager.listError
}

func (manager *fakeProcessManager) VerifyRunning(contextValue context.Context, runningProcess domain.RunningProcess) error {
	manager.verifiedProcesses = append(manager.verifiedProcesses, runningProcess)
	if cancellationError := contextValue.Err(); cancellationError != nil {
		return cancellationError
	}
	if len(manager.verifiedProcesses) == manager.verificationFailure {
		return manager.verificationError
	}
	return nil
}

func (manager *fakeProcessManager) Terminate(contextValue context.Context, runningProcess domain.RunningProcess) error {
	manager.terminatedProcesses = append(manager.terminatedProcesses, runningProcess)
	return nil
}

type fakeWindowManager struct {
	waitedProcessIDs []uint32
	activatedHandles []windowmanager.Handle
	positions        [][2]int
	waitError        error
	activationError  error
	afterActivation  func()
}

func (manager *fakeWindowManager) WaitForMainWindow(contextValue context.Context, processID uint32) (windowmanager.Handle, error) {
	manager.waitedProcessIDs = append(manager.waitedProcessIDs, processID)
	return windowmanager.Handle(processID), manager.waitError
}

func (manager *fakeWindowManager) ActivateWindow(windowHandle windowmanager.Handle) error {
	manager.activatedHandles = append(manager.activatedHandles, windowHandle)
	if manager.afterActivation != nil {
		manager.afterActivation()
	}
	return manager.activationError
}

func (manager *fakeWindowManager) MoveWindow(windowHandle windowmanager.Handle, horizontalPosition int, verticalPosition int) error {
	manager.positions = append(manager.positions, [2]int{horizontalPosition, verticalPosition})
	return nil
}

func newTestApplication(processManager *fakeProcessManager, windowManager *fakeWindowManager) *Application {
	return NewApplication(nil, nil, processManager, windowManager, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func createLaunchTestInstance(folderName string) domain.TelegramInstance {
	workingDirectory := filepath.Join(`C:\Telegram`, folderName)
	executablePath := filepath.Join(workingDirectory, "Telegram.exe")
	return domain.TelegramInstance{
		ID:               strings.ToLower(executablePath),
		FolderName:       filepath.Base(workingDirectory),
		ExecutablePath:   executablePath,
		WorkingDirectory: workingDirectory,
	}
}

func createLaunchTestProcess(instance domain.TelegramInstance, processID uint32) domain.RunningProcess {
	return domain.RunningProcess{
		Identity: domain.ProcessIdentity{
			ProcessID:      processID,
			CreationTime:   time.Date(2026, time.September, 27, 12, 0, 0, 0, time.UTC),
			ExecutablePath: instance.ExecutablePath,
		},
		FolderName:     instance.FolderName,
		ExecutablePath: instance.ExecutablePath,
		MarkStatus:     domain.MarkStatusNone,
	}
}
