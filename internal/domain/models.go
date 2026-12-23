package domain

import "time"

type MarkStatus string

const (
	MarkStatusNone      MarkStatus = "none"
	MarkStatusMarked    MarkStatus = "marked"
	MarkStatusImportant MarkStatus = "important"
)

type TelegramInstance struct {
	ID               string
	FolderName       string
	ExecutablePath   string
	WorkingDirectory string
}

type ProcessIdentity struct {
	ProcessID      uint32
	CreationTime   time.Time
	ExecutablePath string
}

type RunningProcess struct {
	Identity       ProcessIdentity
	FolderName     string
	ExecutablePath string
	MarkStatus     MarkStatus
}

type LaunchOptions struct {
	Delay        time.Duration
	WindowOffset int
}

type LaunchResult struct {
	Instance    TelegramInstance
	Process     RunningProcess
	Reused      bool
	Error       error
	WindowError error
}

type TerminationResult struct {
	Process   RunningProcess
	Protected bool
	Error     error
}
