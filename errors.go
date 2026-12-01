package vigilo

import (
	"errors"
	"fmt"
)

// Code is a stable, machine-readable error identifier.
type Code string

const (
	InvalidConfig         Code = "INVALID_CONFIG"
	InvalidCron           Code = "INVALID_CRON"
	InvalidTime           Code = "INVALID_TIME"
	InvalidTimezone       Code = "INVALID_TIMEZONE"
	UnnamedTask           Code = "UNNAMED_TASK"
	BackgroundUnsupported Code = "BACKGROUND_UNSUPPORTED"
	OutputUnsupported     Code = "OUTPUT_UNSUPPORTED"
	OutputFailed          Code = "OUTPUT_FAILED"
	CacheFailed           Code = "CACHE_FAILED"
	RunFailed             Code = "RUN_FAILED"
	RunPanicked           Code = "RUN_PANICKED"
	TaskNotFound          Code = "TASK_NOT_FOUND"
	JobDispatchFailed     Code = "JOB_DISPATCH_FAILED"
	PingFailed            Code = "PING_FAILED"
	MailFailed            Code = "MAIL_FAILED"
)

// Error is the single error type returned across vigilo boundaries.
// Match with errors.Is(err, vigilo.ErrRunFailed) or vigilo.CodeOf.
type Error struct {
	Code    Code
	Message string
	Err     error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("vigilo: %s: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("vigilo: %s: %s: %v", e.Code, e.Message, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

// Is matches on Code so sentinels work with errors.Is.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// Sentinels for errors.Is.
var (
	ErrInvalidConfig = &Error{Code: InvalidConfig}
	ErrInvalidCron   = &Error{Code: InvalidCron}
	ErrRunFailed     = &Error{Code: RunFailed}
	ErrRunPanicked   = &Error{Code: RunPanicked}
	ErrTaskNotFound  = &Error{Code: TaskNotFound}
	ErrCacheFailed   = &Error{Code: CacheFailed}
)

// Newf builds an Error.
func Newf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Wrap builds an Error around cause.
func Wrap(code Code, cause error, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), Err: cause}
}

// CodeOf returns the Code of the first *Error in err's chain, or "".
func CodeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}
