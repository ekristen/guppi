package common

import "errors"

// ExitError carries a process exit code that is part of the CLI's contract.
type ExitError struct {
	Code int
	Msg  string
}

func (e *ExitError) Error() string { return e.Msg }

// Exit returns an error that makes the process exit with code, printing msg if set.
func Exit(code int, msg string) error { return &ExitError{Code: code, Msg: msg} }

// ExitCodeOf reports the exit code an error carries, if it carries one.
func ExitCodeOf(err error) (int, bool) {
	var e *ExitError
	if errors.As(err, &e) {
		return e.Code, true
	}
	return 0, false
}
