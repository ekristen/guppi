//go:build unix

package api

import "syscall"

func umask() int { return syscall.Umask(0o177) }

func restoreUmask(old int) { syscall.Umask(old) }
