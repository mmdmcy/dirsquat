package ui

import (
	"fmt"
	"os"
	"os/exec"
)

// revealInFileManager opens path in the system's file manager, with the item
// selected where the platform can: Explorer's /select, Finder's open -R, or
// the freedesktop FileManager1 call on Linux, falling back to opening the
// folder that holds it.
func revealInFileManager(path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("path does not exist: %s", path)
	}
	return reveal(path)
}

// start runs a command without waiting for it to end, reaping it in the background.
func start(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
