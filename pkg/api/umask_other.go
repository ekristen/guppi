//go:build !unix

package api

func umask() int { return 0 }

func restoreUmask(int) {}
