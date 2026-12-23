package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

func NewLogger() (*slog.Logger, io.Closer, error) {
	localDataDirectory, directoryError := os.UserCacheDir()
	if directoryError != nil {
		return nil, nil, fmt.Errorf("determine log directory: %w", directoryError)
	}

	logDirectory := filepath.Join(localDataDirectory, "TelegramLauncher", "logs")
	if createError := os.MkdirAll(logDirectory, 0o755); createError != nil {
		return nil, nil, fmt.Errorf("create log directory: %w", createError)
	}

	logFilePath := filepath.Join(logDirectory, "launcher.log")
	logFile, openError := os.OpenFile(logFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if openError != nil {
		return nil, nil, fmt.Errorf("open log file: %w", openError)
	}

	logger := slog.New(slog.NewTextHandler(logFile, &slog.HandlerOptions{Level: slog.LevelInfo}))
	return logger, logFile, nil
}
