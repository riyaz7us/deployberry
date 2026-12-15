// Package errs gives errors a message that says what failed and the place where it happened.
//
// Wrap an error where it comes from outside this program (the database, a file, a command, Docker)
// or where it changes meaning, with a message for the user that names the operation:
//
//	if err := db.Create(b).Error; err != nil {
//		return nil, errs.Wrap(err, "Failed to create the backup record")
//	}
//
// The first Wrap or New in a chain records the call stack. Outer ones only add their message.
// An error that is already a sentence for the user, such as "not enough disk space", needs no wrap.
// Respond sends an error to the API: the top-level message for the UI, and the details for a
// developer.
package errs

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
)

const module = "github.com/riyaz7us/deployberry/"

// Error is an error with a message that says what failed, its cause, and where it was made.
type Error struct {
	Message string
	Cause   error
	stack   []uintptr
}

func (e *Error) Error() string {
	if e.Cause == nil {
		return e.Message
	}
	return e.Message + ": " + e.Cause.Error()
}

func (e *Error) Unwrap() error { return e.Cause }

// New returns an error with the message and the stack of its caller.
func New(message string) error {
	return &Error{Message: message, stack: callers()}
}

// Newf is New with a formatted message.
func Newf(format string, args ...any) error {
	return &Error{Message: fmt.Sprintf(format, args...), stack: callers()}
}

// Wrap adds a message to err, and the stack of its caller if err has none. It returns nil for nil.
func Wrap(err error, message string) error {
	if err == nil {
		return nil
	}
	e := &Error{Message: message, Cause: err}
	if Stack(err) == nil {
		e.stack = callers()
	}
	return e
}

// Wrapf is Wrap with a formatted message.
func Wrapf(err error, format string, args ...any) error {
	if err == nil {
		return nil
	}
	e := &Error{Message: fmt.Sprintf(format, args...), Cause: err}
	if Stack(err) == nil {
		e.stack = callers()
	}
	return e
}

// Message returns the top-level message of err: its text up to the cause of the outermost Error.
// Messages that fmt.Errorf put around that Error, with %w at the end, are kept. An error without
// an Error in its chain is returned whole.
func Message(err error) string {
	if err == nil {
		return ""
	}
	full := err.Error()
	var e *Error
	if !errors.As(err, &e) || e.Cause == nil {
		return full
	}
	if top, ok := strings.CutSuffix(full, ": "+e.Cause.Error()); ok {
		return top
	}
	return full
}

// Stack returns where the innermost Error of the chain was made, most recent call first, as
// "package.Function (file.go:line)". Only functions of this program are listed.
func Stack(err error) []string {
	var pcs []uintptr
	for err != nil {
		if e, ok := err.(*Error); ok && e.stack != nil {
			pcs = e.stack
		}
		err = unwrapOne(err)
	}
	if pcs == nil {
		return nil
	}
	var stack []string
	frames := runtime.CallersFrames(pcs)
	for {
		f, more := frames.Next()
		if name, ok := strings.CutPrefix(f.Function, module+"internal/"); ok {
			file := f.File[strings.LastIndex(f.File, "/")+1:]
			stack = append(stack, fmt.Sprintf("%s (%s:%d)", name, file, f.Line))
		}
		if !more {
			return stack
		}
	}
}

// unwrapOne follows the first cause of err, also through errors.Join.
func unwrapOne(err error) error {
	switch u := err.(type) {
	case interface{ Unwrap() error }:
		return u.Unwrap()
	case interface{ Unwrap() []error }:
		if errs := u.Unwrap(); len(errs) > 0 {
			return errs[0]
		}
	}
	return nil
}

// callers records the stack of the function that called New or Wrap.
func callers() []uintptr {
	pcs := make([]uintptr, 32)
	return pcs[:runtime.Callers(3, pcs)]
}
