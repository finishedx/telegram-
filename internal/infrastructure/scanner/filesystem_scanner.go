package scanner

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"telegram-launcher/internal/domain"
)

type FileSystemScanner struct{}

func NewFileSystemScanner() *FileSystemScanner {
	return &FileSystemScanner{}
}

func (scanner *FileSystemScanner) ScanRecursively(contextValue context.Context, rootDirectory string) ([]domain.TelegramInstance, error) {
	instancesByPath := make(map[string]domain.TelegramInstance)
	walkError := filepath.WalkDir(rootDirectory, func(currentPath string, directoryEntry fs.DirEntry, entryError error) error {
		if cancellationError := contextValue.Err(); cancellationError != nil {
			return cancellationError
		}
		if directoryEntry != nil && directoryEntry.IsDir() && isCacheDirectory(directoryEntry.Name()) {
			return filepath.SkipDir
		}
		if entryError != nil {
			return entryError
		}
		if !directoryEntry.IsDir() && strings.EqualFold(directoryEntry.Name(), "Telegram.exe") {
			instance, instanceError := createInstance(currentPath)
			if instanceError != nil {
				return instanceError
			}
			instancesByPath[instance.ID] = instance
		}
		return nil
	})
	if walkError != nil {
		return nil, fmt.Errorf("scan Telegram instances: %w", walkError)
	}

	instances := make([]domain.TelegramInstance, 0, len(instancesByPath))
	for _, instance := range instancesByPath {
		instances = append(instances, instance)
	}
	sort.Slice(instances, func(firstIndex, secondIndex int) bool {
		return strings.ToLower(instances[firstIndex].ExecutablePath) < strings.ToLower(instances[secondIndex].ExecutablePath)
	})
	return instances, nil
}

func (scanner *FileSystemScanner) ScanByFolderNames(contextValue context.Context, rootDirectory string, folderNames []string) ([]domain.TelegramInstance, []string, error) {
	orderedNames := normalizeFolderNames(folderNames)
	// Both scan modes share traversal, cache exclusions, and stable path ordering.
	allInstances, scanError := scanner.ScanRecursively(contextValue, rootDirectory)
	if scanError != nil {
		return nil, nil, fmt.Errorf("scan specified Telegram instances: %w", scanError)
	}

	instancesByName := make(map[string][]domain.TelegramInstance)
	for _, instance := range allInstances {
		normalizedName := strings.ToLower(instance.FolderName)
		instancesByName[normalizedName] = append(instancesByName[normalizedName], instance)
	}

	var instances []domain.TelegramInstance
	var missingNames []string
	for _, folderName := range orderedNames {
		matches := instancesByName[strings.ToLower(folderName)]
		if len(matches) == 0 {
			missingNames = append(missingNames, folderName)
			continue
		}
		instances = append(instances, matches...)
	}
	return instances, missingNames, nil
}

func isCacheDirectory(directoryName string) bool {
	return strings.EqualFold(directoryName, "temp") || strings.EqualFold(directoryName, "tupdates")
}

func createInstance(executablePath string) (domain.TelegramInstance, error) {
	absolutePath, absoluteError := filepath.Abs(executablePath)
	if absoluteError != nil {
		return domain.TelegramInstance{}, fmt.Errorf("resolve Telegram path: %w", absoluteError)
	}
	cleanPath := filepath.Clean(absolutePath)
	workingDirectory := filepath.Dir(cleanPath)
	return domain.TelegramInstance{
		ID:               strings.ToLower(cleanPath),
		FolderName:       filepath.Base(workingDirectory),
		ExecutablePath:   cleanPath,
		WorkingDirectory: workingDirectory,
	}, nil
}

func normalizeFolderNames(folderNames []string) []string {
	seenNames := make(map[string]struct{}, len(folderNames))
	orderedNames := make([]string, 0, len(folderNames))
	for _, folderName := range folderNames {
		trimmedName := strings.TrimSpace(folderName)
		if trimmedName == "" {
			continue
		}
		normalizedName := strings.ToLower(trimmedName)
		if _, alreadySeen := seenNames[normalizedName]; alreadySeen {
			continue
		}
		seenNames[normalizedName] = struct{}{}
		orderedNames = append(orderedNames, trimmedName)
	}
	return orderedNames
}
