//go:build windows

package process

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"telegram-launcher/internal/domain"
)

func TestWindowsManagerTerminatesTelegramProcess(testContext *testing.T) {
	targetProcess := startTelegramTestProcess(testContext)
	manager := NewWindowsManager()
	if verificationError := manager.VerifyRunning(context.Background(), targetProcess); verificationError != nil {
		testContext.Fatalf("helper must be alive before termination: %v", verificationError)
	}
	if terminationError := manager.Terminate(context.Background(), targetProcess); terminationError != nil {
		testContext.Fatalf("terminate Telegram test process: %v", terminationError)
	}
	if verificationError := manager.VerifyRunning(context.Background(), targetProcess); verificationError == nil {
		testContext.Fatal("helper must no longer be alive after termination")
	}
}

func TestVerifyRunningRejectsChangedOrIncompleteIdentity(testContext *testing.T) {
	targetProcess := startTelegramTestProcess(testContext)
	manager := NewWindowsManager()
	for _, scenario := range []struct {
		name   string
		change func(*domain.ProcessIdentity)
	}{
		{name: "changed creation time", change: func(identity *domain.ProcessIdentity) { identity.CreationTime = identity.CreationTime.Add(time.Second) }},
		{name: "changed executable", change: func(identity *domain.ProcessIdentity) {
			identity.ExecutablePath = filepath.Join(testContext.TempDir(), "Telegram.exe")
		}},
		{name: "missing creation time", change: func(identity *domain.ProcessIdentity) { identity.CreationTime = time.Time{} }},
		{name: "missing executable", change: func(identity *domain.ProcessIdentity) { identity.ExecutablePath = "" }},
		{name: "invalid PID", change: func(identity *domain.ProcessIdentity) { identity.ProcessID = 0 }},
	} {
		testContext.Run(scenario.name, func(testContext *testing.T) {
			changedProcess := targetProcess
			scenario.change(&changedProcess.Identity)
			if verificationError := manager.VerifyRunning(context.Background(), changedProcess); verificationError == nil {
				testContext.Fatal("expected identity verification to fail")
			}
		})
	}
	contextValue, cancelFunction := context.WithCancel(context.Background())
	cancelFunction()
	if verificationError := manager.VerifyRunning(contextValue, targetProcess); !errors.Is(verificationError, context.Canceled) {
		testContext.Fatalf("expected cancellation, got %v", verificationError)
	}
	if verificationError := manager.VerifyRunning(context.Background(), targetProcess); verificationError != nil {
		testContext.Fatalf("verification must not modify or terminate the helper: %v", verificationError)
	}
}

func TestTelegramHelperProcess(testContext *testing.T) {
	if os.Getenv("TELEGRAM_LAUNCHER_TEST_HELPER") != "1" {
		return
	}
	fmt.Println("ready")
	time.Sleep(30 * time.Second)
	os.Exit(0)
}

func startTelegramTestProcess(testContext *testing.T) domain.RunningProcess {
	testContext.Helper()
	helperExecutablePath := filepath.Join(testContext.TempDir(), "Telegram.exe")
	testExecutablePath, executableError := os.Executable()
	if executableError != nil {
		testContext.Fatalf("locate test executable: %v", executableError)
	}
	copyExecutableFile(testContext, testExecutablePath, helperExecutablePath)
	helperCommand := exec.Command(helperExecutablePath, "-test.run=^TestTelegramHelperProcess$")
	helperCommand.Env = append(os.Environ(), "TELEGRAM_LAUNCHER_TEST_HELPER=1")
	standardOutput, pipeError := helperCommand.StdoutPipe()
	if pipeError != nil {
		testContext.Fatalf("create readiness pipe: %v", pipeError)
	}
	if startError := helperCommand.Start(); startError != nil {
		testContext.Fatalf("start isolated Telegram test process: %v", startError)
	}
	testContext.Cleanup(func() {
		_ = helperCommand.Process.Kill()
		_ = helperCommand.Wait()
	})
	readyChannel := make(chan bool, 1)
	go func() {
		outputScanner := bufio.NewScanner(standardOutput)
		readyChannel <- outputScanner.Scan() && outputScanner.Text() == "ready"
	}()
	select {
	case ready := <-readyChannel:
		if !ready {
			testContext.Fatal("helper exited before reporting readiness")
		}
	case <-time.After(10 * time.Second):
		testContext.Fatal("timed out waiting for helper readiness")
	}
	runningProcess, inspectError := inspectRunningProcess(uint32(helperCommand.Process.Pid))
	if inspectError != nil {
		testContext.Fatalf("inspect running helper: %v", inspectError)
	}
	return runningProcess
}

func copyExecutableFile(t *testing.T, sourcePath string, destinationPath string) {
	t.Helper()
	sourceFile, openSourceError := os.Open(sourcePath)
	if openSourceError != nil {
		t.Fatalf("open test executable: %v", openSourceError)
	}
	defer sourceFile.Close()

	destinationFile, createDestinationError := os.Create(destinationPath)
	if createDestinationError != nil {
		t.Fatalf("create Telegram test executable: %v", createDestinationError)
	}
	if _, copyError := io.Copy(destinationFile, sourceFile); copyError != nil {
		_ = destinationFile.Close()
		t.Fatalf("copy Telegram test executable: %v", copyError)
	}
	if closeError := destinationFile.Close(); closeError != nil {
		t.Fatalf("close Telegram test executable: %v", closeError)
	}
}
