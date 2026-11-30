package apperr

import (
	"errors"
	"fmt"
	"strings"
)

const (
	CodeUnauthenticated    = "UNAUTHENTICATED"
	CodeInvalidCredentials = "INVALID_CREDENTIALS"
	CodeAccountDisabled    = "ACCOUNT_DISABLED"
	CodeForbidden          = "FORBIDDEN"
	CodeCSRFFailed         = "CSRF_FAILED"
	CodeValidationFailed   = "VALIDATION_FAILED"
	CodeNotFound           = "NOT_FOUND"
	CodeConflict           = "CONFLICT"
	CodeLastSuperAdmin     = "LAST_SUPER_ADMIN"
	CodePasswordChangeReq  = "PASSWORD_CHANGE_REQUIRED"
	CodeSetupCompleted     = "SETUP_COMPLETED"
	CodeNotImplemented     = "NOT_IMPLEMENTED"
	CodeInternal           = "INTERNAL"
	CodeServiceUnavailable = "SERVICE_UNAVAILABLE"
	CodeDriverUnsupported  = "DRIVER_UNSUPPORTED"

	CodeServerNotRunning      = "SERVER_NOT_RUNNING"
	CodeServerAlreadyRunning  = "SERVER_ALREADY_RUNNING"
	CodeJobConflict           = "JOB_CONFLICT"
	CodeConfigStale           = "CONFIG_STALE"
	CodeConfigInvalid         = "CONFIG_INVALID"
	CodeTelnetUnavailable     = "TELNET_UNAVAILABLE"
	CodeTelnetQueueFull       = "TELNET_QUEUE_FULL"
	CodeCommandNotAllowed     = "COMMAND_NOT_ALLOWED"
	CodeSteamCMDNotFound      = "STEAMCMD_NOT_FOUND"
	CodeSteamCMDBusy          = "STEAMCMD_BUSY"
	CodeSteamCMDInstallFailed = "STEAMCMD_INSTALL_FAILED"
	CodePlatformUnsupported   = "PLATFORM_UNSUPPORTED"
	CodeUploadTooLarge        = "UPLOAD_TOO_LARGE"
	CodeUnsupportedArchive    = "UNSUPPORTED_ARCHIVE"
	CodeRestoreFailed         = "RESTORE_FAILED"
	CodeDriverNotReady        = "DRIVER_NOT_READY"
	// CodeGameCommandFailed 表示指令已发出但游戏回显为拒绝，操作未生效。
	CodeGameCommandFailed = "GAME_COMMAND_FAILED"
	CodeUpdateFailed      = "UPDATE_FAILED"
)

type Error struct {
	Code    string
	Message string
	Details map[string]any
	Cause   error
}

func New(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

func Newf(code, message string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(message, args...)}
}

func Wrap(code, message string, cause error) *Error {
	return &Error{Code: code, Message: message, Cause: cause}
}

func NotImplemented(what string) *Error {
	return Newf(CodeNotImplemented, "%s 尚未实现", what)
}

func (e *Error) Error() string {
	return e.Message
}

func Detail(err error) string {
	if err == nil {
		return ""
	}
	var target *Error
	if !errors.As(err, &target) {
		return err.Error()
	}
	message := strings.TrimSpace(target.Message)
	cause := target.Cause
	for depth := 0; cause != nil && depth < 4; depth++ {
		causeText := strings.TrimSpace(cause.Error())
		if causeText == "" || strings.Contains(message, causeText) {
			break
		}
		if len(message)+len(causeText) > 480 {
			message += ": " + causeText[:480-len(message)-2] + "…"
			return message
		}
		message += ": " + causeText
		var nested *Error
		if errors.As(cause, &nested) {
			cause = nested.Cause
		} else {
			break
		}
	}
	return message
}

func (e *Error) Unwrap() error {
	return e.Cause
}

func (e *Error) WithDetails(details map[string]any) *Error {
	clone := *e
	clone.Details = details
	return &clone
}

func (e *Error) WithField(field, message string) *Error {
	clone := *e
	fields := map[string]string{}
	if existing, ok := clone.Details["fields"].(map[string]string); ok {
		for k, v := range existing {
			fields[k] = v
		}
	}
	fields[field] = message
	clone.Details = map[string]any{"fields": fields}
	return &clone
}

var logTexts = map[string]string{
	CodeUnauthenticated:       "not authenticated",
	CodeInvalidCredentials:    "invalid credentials",
	CodeAccountDisabled:       "account disabled",
	CodeForbidden:             "permission denied",
	CodeCSRFFailed:            "csrf validation failed",
	CodeValidationFailed:      "validation failed",
	CodeNotFound:              "not found",
	CodeConflict:              "conflict",
	CodeLastSuperAdmin:        "last super admin",
	CodePasswordChangeReq:     "password change required",
	CodeSetupCompleted:        "setup already completed",
	CodeNotImplemented:        "not implemented",
	CodeInternal:              "internal error",
	CodeServiceUnavailable:    "service unavailable",
	CodeDriverUnsupported:     "driver unsupported",
	CodeServerNotRunning:      "server not running",
	CodeServerAlreadyRunning:  "server already running",
	CodeJobConflict:           "job conflict",
	CodeConfigStale:           "config is stale",
	CodeConfigInvalid:         "config invalid",
	CodeTelnetUnavailable:     "telnet unavailable",
	CodeTelnetQueueFull:       "telnet queue full",
	CodeCommandNotAllowed:     "command not allowed",
	CodeSteamCMDNotFound:      "steamcmd not found",
	CodeSteamCMDBusy:          "steamcmd busy",
	CodeSteamCMDInstallFailed: "steamcmd install failed",
	CodePlatformUnsupported:   "platform unsupported",
	CodeUploadTooLarge:        "upload too large",
	CodeUnsupportedArchive:    "unsupported archive",
	CodeRestoreFailed:         "restore failed",
	CodeDriverNotReady:        "driver not ready",
}

func Code(err error) string {
	var target *Error
	if errors.As(err, &target) {
		return target.Code
	}
	return CodeInternal
}

func LogText(err error) string {
	if err == nil {
		return ""
	}
	var target *Error
	if errors.As(err, &target) {
		if target.Message != "" && isASCII(target.Message) {
			return target.Code + ": " + target.Message
		}
		if text, ok := logTexts[target.Code]; ok {
			return target.Code + ": " + text
		}
		return target.Code
	}
	return err.Error()
}

func isASCII(value string) bool {
	for _, current := range value {
		if current > 127 {
			return false
		}
	}
	return true
}

func Is(err error, code string) bool {
	return Code(err) == code
}

func Details(err error) map[string]any {
	var target *Error
	if errors.As(err, &target) {
		return target.Details
	}
	return nil
}
