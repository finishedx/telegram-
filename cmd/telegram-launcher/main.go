//go:build windows

package main

import (
	"fmt"
	"os"

	"github.com/lxn/walk"

	"telegram-launcher/internal/application"
	configstore "telegram-launcher/internal/infrastructure/config"
	"telegram-launcher/internal/infrastructure/logging"
	processmanager "telegram-launcher/internal/infrastructure/process"
	"telegram-launcher/internal/infrastructure/scanner"
	windowmanager "telegram-launcher/internal/infrastructure/window"
	"telegram-launcher/internal/ui"
)

func main() {
	logger, logCloser, loggerError := logging.NewLogger()
	if loggerError != nil {
		walk.MsgBox(nil, "TG启动器启动失败", loggerError.Error(), walk.MsgBoxIconError)
		os.Exit(1)
	}
	defer logCloser.Close()

	configRepository, repositoryError := configstore.NewRepository()
	if repositoryError != nil {
		logger.Error("initialize config repository", "error", repositoryError)
		walk.MsgBox(nil, "TG启动器启动失败", repositoryError.Error(), walk.MsgBoxIconError)
		os.Exit(1)
	}

	applicationService := application.NewApplication(
		configRepository,
		scanner.NewFileSystemScanner(),
		processmanager.NewWindowsManager(),
		windowmanager.NewWindowsManager(),
		logger,
	)
	mainWindow, windowError := ui.NewMainWindow(applicationService)
	if windowError != nil {
		logger.Error("create main window", "error", windowError)
		walk.MsgBox(nil, "TG启动器启动失败", fmt.Sprintf("无法创建主窗口：%v", windowError), walk.MsgBoxIconError)
		os.Exit(1)
	}

	mainWindow.Run()
}
