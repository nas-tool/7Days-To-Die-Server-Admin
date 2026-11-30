package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

type errorEnvelope struct {
	Error errorPayload `json:"error"`
}

type errorPayload struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Details   map[string]any `json:"details,omitempty"`
	RequestID string         `json:"request_id,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	code := apperr.Code(err)
	message := err.Error()
	if code == apperr.CodeInternal || code == "" {
		code = apperr.CodeInternal
		message = "服务器内部错误，请查看面板日志"
	}
	writeJSON(w, statusForCode(code), errorEnvelope{Error: errorPayload{
		Code:      code,
		Message:   message,
		Details:   apperr.Details(err),
		RequestID: requestIDFrom(r.Context()),
	}})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return apperr.Wrap(apperr.CodeValidationFailed, "请求体格式错误", err)
	}
	return nil
}

func statusForCode(code string) int {
	switch code {
	case apperr.CodeUnauthenticated, apperr.CodeInvalidCredentials:
		return http.StatusUnauthorized
	case apperr.CodeAccountDisabled, apperr.CodeForbidden, apperr.CodeCSRFFailed,
		apperr.CodePasswordChangeReq, apperr.CodeCommandNotAllowed:
		return http.StatusForbidden
	case apperr.CodeValidationFailed, apperr.CodeConfigInvalid:
		return http.StatusBadRequest
	case apperr.CodeNotFound:
		return http.StatusNotFound
	case apperr.CodeConflict, apperr.CodeLastSuperAdmin, apperr.CodeSetupCompleted,
		apperr.CodeJobConflict, apperr.CodeServerNotRunning, apperr.CodeServerAlreadyRunning,
		apperr.CodeConfigStale, apperr.CodeSteamCMDBusy, apperr.CodeRestoreFailed,
		apperr.CodeGameCommandFailed, "ENV_CHECK_FAILED":
		return http.StatusConflict
	case apperr.CodeDriverUnsupported, apperr.CodePlatformUnsupported,
		apperr.CodeSteamCMDNotFound, apperr.CodeDriverNotReady, "DRIVER_PATH_INVALID":
		return http.StatusPreconditionFailed
	case apperr.CodeTelnetUnavailable, apperr.CodeServiceUnavailable:
		return http.StatusServiceUnavailable
	case apperr.CodeTelnetQueueFull:
		return http.StatusTooManyRequests
	case apperr.CodeSteamCMDInstallFailed:
		return http.StatusBadGateway
	case apperr.CodeNotImplemented:
		return http.StatusNotImplemented
	case apperr.CodeUploadTooLarge:
		return http.StatusRequestEntityTooLarge
	case apperr.CodeUnsupportedArchive:
		return http.StatusUnsupportedMediaType
	case apperr.CodeInternal:
		return http.StatusInternalServerError
	default:
		return http.StatusInternalServerError
	}
}
