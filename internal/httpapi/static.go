package httpapi

import (
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, r, apperr.New(apperr.CodeNotFound, "接口不存在"))
		return
	}
	if s.deps.Assets == nil {
		writeError(w, r, apperr.New(apperr.CodeServiceUnavailable, "前端资源未打包到二进制"))
		return
	}
	cleaned := path.Clean("/" + r.URL.Path)
	relative := strings.TrimPrefix(cleaned, "/")
	if relative == "" || strings.HasSuffix(r.URL.Path, "/") {
		relative = path.Join(relative, "index.html")
	}
	file, resolved, err := s.openAsset(relative)
	if err != nil {
		s.serveNotFound(w, r)
		return
	}
	relative = resolved
	defer func() {
		_ = file.Close()
	}()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		s.serveNotFound(w, r)
		return
	}
	reader, ok := file.(io.ReadSeeker)
	if !ok {
		s.serveNotFound(w, r)
		return
	}
	if strings.HasSuffix(relative, ".html") {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeContent(w, r, relative, info.ModTime(), reader)
}

func (s *Server) openAsset(relative string) (fs.File, string, error) {
	file, err := s.deps.Assets.Open(relative)
	if err != nil {
		return nil, relative, err
	}
	info, statErr := file.Stat()
	if statErr != nil {
		_ = file.Close()
		return nil, relative, statErr
	}
	if !info.IsDir() {
		return file, relative, nil
	}
	_ = file.Close()
	nested := path.Join(relative, "index.html")
	candidate, nestedErr := s.deps.Assets.Open(nested)
	if nestedErr != nil {
		return nil, relative, nestedErr
	}
	return candidate, nested, nil
}

func (s *Server) serveNotFound(w http.ResponseWriter, r *http.Request) {
	content, err := fs.ReadFile(s.deps.Assets, "404.html")
	if err != nil {
		writeError(w, r, apperr.New(apperr.CodeNotFound, "页面不存在"))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write(content)
}
