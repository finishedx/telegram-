//go:build windows

package config

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const moveFileReplaceExisting = 0x00000001

var (
	kernel32Library     = windows.NewLazySystemDLL("kernel32.dll")
	moveFileExProcedure = kernel32Library.NewProc("MoveFileExW")
)

func replaceFile(sourcePath string, destinationPath string) error {
	sourcePointer, sourceError := windows.UTF16PtrFromString(sourcePath)
	if sourceError != nil {
		return sourceError
	}
	destinationPointer, destinationError := windows.UTF16PtrFromString(destinationPath)
	if destinationError != nil {
		return destinationError
	}
	result, _, callError := moveFileExProcedure.Call(
		uintptr(unsafe.Pointer(sourcePointer)),
		uintptr(unsafe.Pointer(destinationPointer)),
		moveFileReplaceExisting,
	)
	if result == 0 {
		return fmt.Errorf("MoveFileExW: %w", callError)
	}
	return nil
}
