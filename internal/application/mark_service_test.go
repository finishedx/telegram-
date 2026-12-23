package application

import (
	"testing"
	"time"

	"telegram-launcher/internal/domain"
)

func TestMarkServiceTreatsUnknownProcessAsUnmarked(t *testing.T) {
	markService := NewMarkService()
	runningProcess := createTestRunningProcess()

	if status := markService.Get(runningProcess.Identity); status != domain.MarkStatusNone {
		t.Fatalf("expected an unknown process to be unmarked, got %q", status)
	}
	if markService.IsProtected(runningProcess) {
		t.Fatal("expected an unknown process not to be protected")
	}

	processesWithMarks := markService.Apply([]domain.RunningProcess{runningProcess})
	if status := processesWithMarks[0].MarkStatus; status != domain.MarkStatusNone {
		t.Fatalf("expected Apply to expose the unmarked status, got %q", status)
	}
}

func TestMarkServiceProtectsOnlyExplicitlyMarkedProcesses(t *testing.T) {
	markService := NewMarkService()
	runningProcess := createTestRunningProcess()

	markService.Set(runningProcess.Identity, domain.MarkStatusMarked)
	if !markService.IsProtected(runningProcess) {
		t.Fatal("expected a marked process to be protected")
	}

	markService.Set(runningProcess.Identity, domain.MarkStatusImportant)
	if !markService.IsProtected(runningProcess) {
		t.Fatal("expected an important process to be protected")
	}

	markService.Set(runningProcess.Identity, domain.MarkStatusNone)
	if markService.IsProtected(runningProcess) {
		t.Fatal("expected an unmarked process not to be protected")
	}
}

func createTestRunningProcess() domain.RunningProcess {
	return domain.RunningProcess{
		Identity: domain.ProcessIdentity{
			ProcessID:      1234,
			CreationTime:   time.Date(2026, time.August, 14, 12, 0, 0, 0, time.UTC),
			ExecutablePath: `C:\Telegram\Telegram.exe`,
		},
		FolderName:     "Telegram",
		ExecutablePath: `C:\Telegram\Telegram.exe`,
		MarkStatus:     domain.MarkStatusNone,
	}
}
