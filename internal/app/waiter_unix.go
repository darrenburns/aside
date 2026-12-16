//go:build unix

package app

import (
	"errors"
	"syscall"
)

func waiterAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
