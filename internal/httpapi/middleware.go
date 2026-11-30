package httpapi

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"runtime/debug"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/auth"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

var staticAssetExtensions = map[string]struct{}{
	".js":    {},
	".mjs":   {},
	".css":   {},
	".map":   {},
	".txt":   {},
	".json":  {},
	".png":   {},
	".jpg":   {},
	".jpeg":  {},
	".gif":   {},
	".svg":   {},
	".ico":   {},
	".webp":  {},
	".woff":  {},
	".woff2": {},
	".ttf":   {},
	".otf":   {},
	".eot":   {},
}

func isStaticAsset(requestPath string) bool {
	if strings.HasPrefix(requestPath, "/_next/") || strings.HasPrefix(requestPath, "/assets/") {
		return true
	}
	extension := strings.ToLower(path.Ext(requestPath))
	_, ok := staticAssetExtensions[extension]
	return ok
}

type ctxKey string

const (
	ctxKeyRequestID ctxKey = "request_id"
	ctxKeyPrincipal ctxKey = "principal"
)

func requestIDFrom(ctx context.Context) string {
	value, _ := ctx.Value(ctxKeyRequestID).(string)
	return value
}

func principalFrom(ctx context.Context) (auth.Principal, bool) {
	value, ok := ctx.Value(ctxKeyPrincipal).(auth.Principal)
	return value, ok
}

func (s *Server) withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			id = store.NewID()
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKeyRequestID, id)))
	})
}

func (s *Server) withRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				s.deps.Logger.Error("panic while handling request",
					"request_id", requestIDFrom(r.Context()),
					"path", r.URL.Path,
					"panic", recovered,
					"stack", string(debug.Stack()))
				writeError(w, r, apperr.New(apperr.CodeInternal, "服务器内部错误"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isStaticAsset(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		started := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		level := slog.LevelInfo
		if recorder.status >= http.StatusInternalServerError {
			level = slog.LevelError
		}
		if r.URL.Path == "/api/v1/events" || r.URL.Path == "/api/v1/logs/stream" {
			level = slog.LevelDebug
		}
		s.deps.Logger.Log(r.Context(), level, "http request",
			"request_id", requestIDFrom(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"status", recorder.status,
			"duration_ms", time.Since(started).Milliseconds())
	})
}

func (s *Server) withCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" {
			parsed, err := url.Parse(origin)
			if err != nil || !s.originAllowed(r, parsed.Host) {
				writeError(w, r, apperr.New(apperr.CodeCSRFFailed, "请求来源校验失败"))
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("X-Requested-With") != "7dtd-admin" {
			writeError(w, r, apperr.New(apperr.CodeCSRFFailed, "缺少必须的请求头"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) originAllowed(r *http.Request, originHost string) bool {
	if strings.EqualFold(originHost, r.Host) {
		return true
	}
	if !s.deps.Config.TrustProxy {
		return false
	}
	forwarded := r.Header.Get("X-Forwarded-Host")
	if forwarded == "" {
		return false
	}
	for _, host := range strings.Split(forwarded, ",") {
		if strings.EqualFold(originHost, strings.TrimSpace(host)) {
			return true
		}
	}
	return false
}

func passwordChangeAllowedPath(path string) bool {
	switch path {
	case "/api/v1/auth/me", "/api/v1/auth/password", "/api/v1/auth/logout":
		return true
	default:
		return false
	}
}

func (s *Server) withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := s.sessionToken(r)
		principal, err := s.deps.Auth.Authenticate(r.Context(), token)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if principal.User.MustChangePassword && !passwordChangeAllowedPath(r.URL.Path) {
			writeError(w, r, apperr.New(apperr.CodePasswordChangeReq, "请先修改初始密码"))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKeyPrincipal, principal)))
	})
}

func (s *Server) requirePermission(permission string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := principalFrom(r.Context())
			if !ok {
				writeError(w, r, apperr.New(apperr.CodeUnauthenticated, "未登录"))
				return
			}
			if !auth.HasPermission(principal.Permissions, permission) {
				writeError(w, r, apperr.New(apperr.CodeForbidden, "没有执行该操作的权限"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Server) clientIP(r *http.Request) string {
	if s.deps.Config.TrustProxy {
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			parts := strings.Split(forwarded, ",")
			return strings.TrimSpace(parts[0])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(s.deps.Config.Session.CookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}
