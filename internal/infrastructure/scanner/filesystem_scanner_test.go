package scanner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestScanByFolderNamesPreservesRequestedOrder(t *testing.T) {
	rootDirectory := t.TempDir()
	createTelegramExecutable(t, rootDirectory, "AccountOne")
	createTelegramExecutable(t, rootDirectory, "AccountTwo")

	fileSystemScanner := NewFileSystemScanner()
	instances, missingNames, scanError := fileSystemScanner.ScanByFolderNames(
		context.Background(),
		rootDirectory,
		[]string{"AccountTwo", "AccountOne", "AccountTwo"},
	)
	if scanError != nil {
		t.Fatalf("ScanByFolderNames returned an error: %v", scanError)
	}
	if len(missingNames) != 0 {
		t.Fatalf("expected no missing names, got %v", missingNames)
	}
	if len(instances) != 2 {
		t.Fatalf("expected 2 instances, got %d", len(instances))
	}
	if instances[0].FolderName != "AccountTwo" || instances[1].FolderName != "AccountOne" {
		t.Fatalf("requested order was not preserved: %q, %q", instances[0].FolderName, instances[1].FolderName)
	}
}

func TestScanRecursivelySkipsCacheSubtrees(testContext *testing.T) {
	rootDirectory := testContext.TempDir()
	for _, folderName := range []string{
		"852 2", "temp-account", "tupdates-backup",
		filepath.Join("852 2", "tupdates", "temp"),
		filepath.Join("852 2", "TeMp", "NestedAccount"),
		filepath.Join("TUPDATES", "DownloadedAccount"),
		filepath.Join("temp", "HiddenAccount"),
	} {
		createTelegramExecutable(testContext, rootDirectory, folderName)
	}
	instances, scanError := NewFileSystemScanner().ScanRecursively(context.Background(), rootDirectory)
	if scanError != nil {
		testContext.Fatalf("scan instances: %v", scanError)
	}
	var folderNames []string
	for _, instance := range instances {
		folderNames = append(folderNames, instance.FolderName)
	}
	if !reflect.DeepEqual(folderNames, []string{"852 2", "temp-account", "tupdates-backup"}) {
		testContext.Fatalf("cache executables leaked into the result or real accounts were excluded: %v", folderNames)
	}
}

func TestScanByFolderNamesCannotSelectCacheExecutables(testContext *testing.T) {
	rootDirectory := testContext.TempDir()
	createTelegramExecutable(testContext, rootDirectory, "Account")
	createTelegramExecutable(testContext, rootDirectory, filepath.Join("Account", "tupdates", "temp"))
	createTelegramExecutable(testContext, rootDirectory, filepath.Join("TeMp", "CachedAccount"))
	instances, missingNames, scanError := NewFileSystemScanner().ScanByFolderNames(context.Background(), rootDirectory, []string{"temp", "CachedAccount", "Account"})
	if scanError != nil {
		testContext.Fatalf("scan specified instances: %v", scanError)
	}
	if len(instances) != 1 || instances[0].FolderName != "Account" || !reflect.DeepEqual(missingNames, []string{"temp", "CachedAccount"}) {
		testContext.Fatalf("specified scan bypassed exclusions: instances=%v missing=%v", instances, missingNames)
	}
}

func TestScanRecursivelySkipsCacheDirectorySelectedAsRoot(testContext *testing.T) {
	for _, directoryName := range []string{"temp", "TuPdAtEs"} {
		testContext.Run(directoryName, func(testContext *testing.T) {
			rootDirectory := testContext.TempDir()
			createTelegramExecutable(testContext, rootDirectory, directoryName)
			instances, scanError := NewFileSystemScanner().ScanRecursively(context.Background(), filepath.Join(rootDirectory, directoryName))
			if scanError != nil || len(instances) != 0 {
				testContext.Fatalf("cache root must produce no instances: %v, %v", instances, scanError)
			}
		})
	}
}

func TestScanByFolderNamesKeepsSameNamedAccountsAndReportsMissing(testContext *testing.T) {
	rootDirectory := testContext.TempDir()
	createTelegramExecutable(testContext, rootDirectory, filepath.Join("GroupB", "Account"))
	createTelegramExecutable(testContext, rootDirectory, filepath.Join("GroupA", "Account"))
	instances, missingNames, scanError := NewFileSystemScanner().ScanByFolderNames(context.Background(), rootDirectory, []string{" Account ", "ACCOUNT", "", "Missing"})
	if scanError != nil || len(instances) != 2 || !reflect.DeepEqual(missingNames, []string{"Missing"}) {
		testContext.Fatalf("unexpected scan result: %v, %v, %v", instances, missingNames, scanError)
	}
	if instances[0].ID == instances[1].ID || instances[0].ExecutablePath >= instances[1].ExecutablePath {
		testContext.Fatal("same-named accounts must keep distinct identities in stable path order")
	}
}

func TestScanRecursivelyReportsCancellationAndMissingRoot(testContext *testing.T) {
	rootDirectory := testContext.TempDir()
	contextValue, cancelFunction := context.WithCancel(context.Background())
	cancelFunction()
	if _, scanError := NewFileSystemScanner().ScanRecursively(contextValue, rootDirectory); !errors.Is(scanError, context.Canceled) {
		testContext.Fatalf("expected cancellation, got %v", scanError)
	}
	if _, scanError := NewFileSystemScanner().ScanRecursively(context.Background(), filepath.Join(rootDirectory, "missing")); !errors.Is(scanError, os.ErrNotExist) {
		testContext.Fatalf("expected missing root error, got %v", scanError)
	}
}

func createTelegramExecutable(t *testing.T, rootDirectory string, folderName string) {
	t.Helper()
	instanceDirectory := filepath.Join(rootDirectory, folderName)
	if createError := os.MkdirAll(instanceDirectory, 0o755); createError != nil {
		t.Fatalf("create instance directory: %v", createError)
	}
	executablePath := filepath.Join(instanceDirectory, "Telegram.exe")
	if writeError := os.WriteFile(executablePath, nil, 0o600); writeError != nil {
		t.Fatalf("create Telegram executable: %v", writeError)
	}
}
