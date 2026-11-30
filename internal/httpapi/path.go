package httpapi

import (
	"net/http"
	"strings"
)

const apiPathPrefix = "/api/v1/"

func normalizeAPIPath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.Path) > len(apiPathPrefix) && strings.HasPrefix(r.URL.Path, apiPathPrefix) && strings.HasSuffix(r.URL.Path, "/") {
			cloned := r.Clone(r.Context())
			copied := *r.URL
			copied.Path = strings.TrimRight(copied.Path, "/")
			copied.RawPath = ""
			cloned.URL = &copied
			next.ServeHTTP(w, cloned)
			return
		}
		next.ServeHTTP(w, r)
	})
}
