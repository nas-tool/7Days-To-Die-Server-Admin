package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
)

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

type changePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

type sessionResponse struct {
	User        userDTO  `json:"user"`
	Permissions []string `json:"permissions"`
	ExpiresAt   int64    `json:"expires_at,omitempty"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var request loginRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	request.Username = strings.TrimSpace(request.Username)
	if request.Username == "" || request.Password == "" {
		writeError(w, r, validationError("username", "账号和密码不能为空"))
		return
	}
	result, err := s.deps.Auth.Login(r.Context(), request.Username, request.Password, s.clientIP(r), r.UserAgent(), request.Remember)
	if err != nil {
		s.recordAudit(r, audit.Entry{
			ActorName: request.Username,
			Action:    audit.ActionLoginFailed,
			IP:        s.clientIP(r),
			Result:    "fail",
			Detail:    map[string]any{"reason": apperr.Code(err)},
		})
		writeError(w, r, err)
		return
	}
	if err := s.recordAudit(r, audit.Entry{
		ActorID:    result.Principal.User.ID,
		ActorName:  result.Principal.User.Username,
		Action:     audit.ActionLogin,
		TargetType: "user",
		TargetID:   result.Principal.User.ID,
		IP:         s.clientIP(r),
	}); err != nil {
		writeError(w, r, err)
		return
	}
	s.setSessionCookie(w, result.Token, result.ExpiresAt)
	writeJSON(w, http.StatusOK, sessionResponse{
		User:        toUserDTO(result.Principal.User),
		Permissions: result.Principal.Permissions,
		ExpiresAt:   result.ExpiresAt.Unix(),
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFrom(r.Context())
	if !ok {
		writeError(w, r, apperr.New(apperr.CodeUnauthenticated, "未登录"))
		return
	}
	writeJSON(w, http.StatusOK, sessionResponse{
		User:        toUserDTO(principal.User),
		Permissions: principal.Permissions,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	if err := s.deps.Auth.Logout(r.Context(), s.sessionToken(r)); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.recordAudit(r, audit.Entry{
		ActorID:   principal.User.ID,
		ActorName: principal.User.Username,
		Action:    audit.ActionLogout,
		IP:        s.clientIP(r),
	}); err != nil {
		writeError(w, r, err)
		return
	}
	s.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFrom(r.Context())
	if !ok {
		writeError(w, r, apperr.New(apperr.CodeUnauthenticated, "未登录"))
		return
	}
	var request changePasswordRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.deps.Auth.ChangePassword(r.Context(), principal.User.ID, principal.SessionID, request.OldPassword, request.NewPassword); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.recordAudit(r, audit.Entry{
		ActorID:    principal.User.ID,
		ActorName:  principal.User.Username,
		Action:     audit.ActionPasswordChange,
		TargetType: "user",
		TargetID:   principal.User.ID,
		IP:         s.clientIP(r),
	}); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.deps.Config.Session.CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   s.secureCookies(),
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.deps.Config.Session.CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   s.secureCookies(),
		MaxAge:   -1,
	})
}

func (s *Server) secureCookies() bool {
	if s.deps.Config.Session.Secure {
		return true
	}
	return strings.HasPrefix(strings.ToLower(s.deps.Config.PublicBaseURL), "https://")
}

func (s *Server) recordAudit(r *http.Request, entry audit.Entry) error {
	entry.UserAgent = r.UserAgent()
	entry.RequestID = requestIDFrom(r.Context())
	return s.deps.Audit.Record(r.Context(), entry)
}

func validationError(field, message string) error {
	return apperr.New(apperr.CodeValidationFailed, "请求参数不合法").WithField(field, message)
}
