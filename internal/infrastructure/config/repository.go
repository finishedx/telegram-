package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type Config struct {
	DefaultTelegramFolder string  `json:"default_tg_folder"`
	AutoRefreshInterval   int     `json:"auto_refresh_interval"`
	LaunchDelaySeconds    float64 `json:"launch_delay"`
	WindowOffset          int     `json:"window_offset"`
}

func DefaultConfig() Config {
	return Config{
		DefaultTelegramFolder: "E:/TG Private chat",
		AutoRefreshInterval:   0,
		LaunchDelaySeconds:    1.0,
		WindowOffset:          50,
	}
}

type Repository struct {
	filePath string
	mutex    sync.Mutex
}

func NewRepository() (*Repository, error) {
	executablePath, executableError := os.Executable()
	if executableError != nil {
		return nil, fmt.Errorf("determine executable path: %w", executableError)
	}

	portablePath := filepath.Join(filepath.Dir(executablePath), "config.json")
	if _, fileError := os.Stat(portablePath); fileError == nil {
		return &Repository{filePath: portablePath}, nil
	} else if !errors.Is(fileError, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect portable config: %w", fileError)
	}

	applicationDataDirectory, directoryError := os.UserConfigDir()
	if directoryError != nil {
		return nil, fmt.Errorf("determine user config directory: %w", directoryError)
	}

	configDirectory := filepath.Join(applicationDataDirectory, "TelegramLauncher")
	if createError := os.MkdirAll(configDirectory, 0o755); createError != nil {
		return nil, fmt.Errorf("create config directory: %w", createError)
	}

	return &Repository{filePath: filepath.Join(configDirectory, "config.json")}, nil
}

func (repository *Repository) FilePath() string {
	return repository.filePath
}

func (repository *Repository) Load() (Config, error) {
	repository.mutex.Lock()
	defer repository.mutex.Unlock()

	configuration := DefaultConfig()
	contents, readError := os.ReadFile(repository.filePath)
	if errors.Is(readError, os.ErrNotExist) {
		if saveError := repository.saveUnlocked(configuration); saveError != nil {
			return configuration, saveError
		}
		return configuration, nil
	}
	if readError != nil {
		return configuration, fmt.Errorf("read config: %w", readError)
	}
	if unmarshalError := json.Unmarshal(contents, &configuration); unmarshalError != nil {
		return DefaultConfig(), fmt.Errorf("parse config: %w", unmarshalError)
	}
	return configuration, nil
}

func (repository *Repository) Save(configuration Config) error {
	repository.mutex.Lock()
	defer repository.mutex.Unlock()
	return repository.saveUnlocked(configuration)
}

func (repository *Repository) saveUnlocked(configuration Config) error {
	contents, marshalError := json.MarshalIndent(configuration, "", "    ")
	if marshalError != nil {
		return fmt.Errorf("encode config: %w", marshalError)
	}
	contents = append(contents, '\n')

	temporaryPath := repository.filePath + ".tmp"
	if writeError := os.WriteFile(temporaryPath, contents, 0o600); writeError != nil {
		return fmt.Errorf("write temporary config: %w", writeError)
	}
	if replaceError := replaceFile(temporaryPath, repository.filePath); replaceError != nil {
		_ = os.Remove(temporaryPath)
		return fmt.Errorf("replace config: %w", replaceError)
	}
	return nil
}
