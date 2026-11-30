package httpapi

import (
	"net/http"
	"testing"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

func TestStatusForCode_WhenBusinessErrors_ExpectDocumentedStatus(t *testing.T) {
	cases := []struct {
		code string
		want int
	}{
		{apperr.CodeUnauthenticated, http.StatusUnauthorized},
		{apperr.CodeInvalidCredentials, http.StatusUnauthorized},
		{apperr.CodeAccountDisabled, http.StatusForbidden},
		{apperr.CodeForbidden, http.StatusForbidden},
		{apperr.CodeCSRFFailed, http.StatusForbidden},
		{apperr.CodeCommandNotAllowed, http.StatusForbidden},
		{apperr.CodeValidationFailed, http.StatusBadRequest},
		{apperr.CodeConfigInvalid, http.StatusBadRequest},
		{apperr.CodeNotFound, http.StatusNotFound},
		{apperr.CodeConflict, http.StatusConflict},
		{apperr.CodeJobConflict, http.StatusConflict},
		{apperr.CodeServerNotRunning, http.StatusConflict},
		{apperr.CodeServerAlreadyRunning, http.StatusConflict},
		{apperr.CodeConfigStale, http.StatusConflict},
		{apperr.CodeRestoreFailed, http.StatusConflict},
		{apperr.CodeDriverUnsupported, http.StatusPreconditionFailed},
		{apperr.CodePlatformUnsupported, http.StatusPreconditionFailed},
		{apperr.CodeSteamCMDNotFound, http.StatusPreconditionFailed},
		{apperr.CodeDriverNotReady, http.StatusPreconditionFailed},
		{"DRIVER_PATH_INVALID", http.StatusPreconditionFailed},
		{apperr.CodeTelnetUnavailable, http.StatusServiceUnavailable},
		{apperr.CodeServiceUnavailable, http.StatusServiceUnavailable},
		{apperr.CodeTelnetQueueFull, http.StatusTooManyRequests},
		{apperr.CodeSteamCMDInstallFailed, http.StatusBadGateway},
		{apperr.CodeNotImplemented, http.StatusNotImplemented},
		{apperr.CodeUploadTooLarge, http.StatusRequestEntityTooLarge},
		{apperr.CodeUnsupportedArchive, http.StatusUnsupportedMediaType},
		{apperr.CodeInternal, http.StatusInternalServerError},
	}
	for _, item := range cases {
		if got := statusForCode(item.code); got != item.want {
			t.Errorf("%s 应映射 %d，实际 %d", item.code, item.want, got)
		}
	}
}
