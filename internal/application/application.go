package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"telegram-launcher/internal/domain"
	configstore "telegram-launcher/internal/infrastructure/config"
	windowmanager "telegram-launcher/internal/infrastructure/window"
)

type Scanner interface {
	ScanRecursively(context.Context, string) ([]domain.TelegramInstance, error)
	ScanByFolderNames(context.Context, string, []string) ([]domain.TelegramInstance, []string, error)
}

type ProcessManager interface {
	Launch(context.Context, domain.TelegramInstance) (domain.RunningProcess, error)
	ListTelegramProcesses(context.Context) ([]domain.RunningProcess, error)
	VerifyRunning(context.Context, domain.RunningProcess) error
	Terminate(context.Context, domain.RunningProcess) error
}

type WindowManager interface {
	WaitForMainWindow(context.Context, uint32) (windowmanager.Handle, error)
	ActivateWindow(windowmanager.Handle) error
	MoveWindow(windowmanager.Handle, int, int) error
}

type Application struct {
	configRepository *configstore.Repository
	scanner          Scanner
	processManager   ProcessManager
	windowManager    WindowManager
	markService      *MarkService
	logger           *slog.Logger
	launchMutex      sync.Mutex
}

func NewApplication(configRepository *configstore.Repository, scanner Scanner, processManager ProcessManager, windowManager WindowManager, logger *slog.Logger) *Application {
	return &Application{
		configRepository: configRepository,
		scanner:          scanner,
		processManager:   processManager,
		windowManager:    windowManager,
		markService:      NewMarkService(),
		logger:           logger,
	}
}

func (application *Application) LoadConfig() (configstore.Config, error) {
	return application.configRepository.Load()
}

func (application *Application) SaveConfig(configuration configstore.Config) error {
	return application.configRepository.Save(configuration)
}

func (application *Application) Scan(contextValue context.Context, rootDirectory string) ([]domain.TelegramInstance, error) {
	if rootDirectory == "" {
		return nil, errors.New("请选择 Telegram 根目录")
	}
	if fileInformation, fileError := os.Stat(rootDirectory); fileError != nil || !fileInformation.IsDir() {
		return nil, errors.New("选择的 Telegram 根目录不存在")
	}
	return application.scanner.ScanRecursively(contextValue, rootDirectory)
}

func (application *Application) ScanSpecified(contextValue context.Context, rootDirectory string, folderNames []string) ([]domain.TelegramInstance, []string, error) {
	if rootDirectory == "" || len(folderNames) == 0 {
		return nil, nil, errors.New("根目录和文件夹名称不能为空")
	}
	return application.scanner.ScanByFolderNames(contextValue, rootDirectory, folderNames)
}

func (application *Application) ListProcesses(contextValue context.Context) ([]domain.RunningProcess, error) {
	processes, listError := application.processManager.ListTelegramProcesses(contextValue)
	if listError != nil {
		return nil, listError
	}
	return application.markService.Apply(processes), nil
}

func (application *Application) LaunchSequentially(contextValue context.Context, instances []domain.TelegramInstance, options domain.LaunchOptions, progressCallback func(string)) []domain.LaunchResult {
	// Serialize check-and-start within this launcher, including overlapping UI tasks.
	application.launchMutex.Lock()
	defer application.launchMutex.Unlock()

	results := make([]domain.LaunchResult, 0, len(instances))
	for instanceIndex, instance := range instances {
		if cancellationError := contextValue.Err(); cancellationError != nil {
			break
		}
		if progressCallback != nil {
			progressCallback(fmt.Sprintf("正在打开 %s（%d/%d）", instance.FolderName, instanceIndex+1, len(instances)))
		}
		result := application.launchOrReuse(contextValue, instance)
		if result.Error != nil {
			application.logger.Error("open Telegram instance", "path", instance.ExecutablePath, "error", result.Error)
		} else {
			windowHandle, windowError := application.prepareProcessWindow(contextValue, result.Process)
			if windowError == nil && options.WindowOffset > 0 {
				horizontalPosition := 100 + instanceIndex*options.WindowOffset
				verticalPosition := 100 + instanceIndex*options.WindowOffset
				windowError = application.windowManager.MoveWindow(windowHandle, horizontalPosition, verticalPosition)
			}
			if windowError == nil {
				windowError = application.windowManager.ActivateWindow(windowHandle)
			}
			result.WindowError = windowError
			if windowError != nil {
				application.logger.Warn("show Telegram window", "pid", result.Process.Identity.ProcessID, "error", windowError)
			}
		}
		results = append(results, result)

		if instanceIndex < len(instances)-1 && options.Delay > 0 {
			select {
			case <-contextValue.Done():
				return results
			case <-time.After(options.Delay):
			}
		}
	}
	return results
}

func (application *Application) launchOrReuse(contextValue context.Context, instance domain.TelegramInstance) domain.LaunchResult {
	result := domain.LaunchResult{Instance: instance}
	processes, listError := application.processManager.ListTelegramProcesses(contextValue)
	if listError != nil {
		result.Error = fmt.Errorf("检查已运行实例失败，未启动新进程: %w", listError)
		return result
	}
	for _, runningProcess := range processes {
		if strings.EqualFold(filepath.Clean(runningProcess.ExecutablePath), filepath.Clean(instance.ExecutablePath)) {
			result.Process = runningProcess
			result.Reused = true
			return result
		}
	}
	result.Process, result.Error = application.processManager.Launch(contextValue, instance)
	return result
}

// OpenProcessWindow never launches a replacement, even when the selected process has exited.
func (application *Application) OpenProcessWindow(contextValue context.Context, runningProcess domain.RunningProcess) error {
	windowHandle, windowError := application.prepareProcessWindow(contextValue, runningProcess)
	if windowError == nil {
		windowError = application.windowManager.ActivateWindow(windowHandle)
	}
	if windowError != nil {
		application.logger.Warn("open existing Telegram window", "pid", runningProcess.Identity.ProcessID, "error", windowError)
	}
	return windowError
}

func (application *Application) prepareProcessWindow(contextValue context.Context, runningProcess domain.RunningProcess) (windowmanager.Handle, error) {
	if verificationError := application.processManager.VerifyRunning(contextValue, runningProcess); verificationError != nil {
		return 0, verificationError
	}
	windowHandle, windowError := application.windowManager.WaitForMainWindow(contextValue, runningProcess.Identity.ProcessID)
	if windowError != nil {
		return 0, windowError
	}
	// Waiting may take seconds; reject exited processes or reused PIDs before acting.
	if verificationError := application.processManager.VerifyRunning(contextValue, runningProcess); verificationError != nil {
		return 0, verificationError
	}
	return windowHandle, nil
}

func (application *Application) TerminateProcesses(contextValue context.Context, processes []domain.RunningProcess, progressCallback func(string)) []domain.TerminationResult {
	results := make([]domain.TerminationResult, 0, len(processes))
	for processIndex, runningProcess := range processes {
		if cancellationError := contextValue.Err(); cancellationError != nil {
			break
		}
		if application.markService.IsProtected(runningProcess) {
			results = append(results, domain.TerminationResult{Process: runningProcess, Protected: true})
			continue
		}
		progressCallback(fmt.Sprintf("正在关闭 %s（%d/%d）", runningProcess.FolderName, processIndex+1, len(processes)))
		terminationError := application.processManager.Terminate(contextValue, runningProcess)
		if terminationError != nil {
			application.logger.Error("terminate Telegram", "pid", runningProcess.Identity.ProcessID, "error", terminationError)
		}
		results = append(results, domain.TerminationResult{Process: runningProcess, Error: terminationError})
	}
	return results
}

func (application *Application) SetMark(process domain.RunningProcess, status domain.MarkStatus) {
	application.markService.Set(process.Identity, status)
}
