package storage

import (
	"net/http"
	"os"
	"path"
	"strings"
)

// MountPublic mounts a storage-backed static file handler on mux. A typical
// pattern is "/uploads/", which serves disk-qualified paths such as
// "/uploads/avatar/202605/u.png" through Manager.OpenPublicPath.
func MountPublic(mux *http.ServeMux, pattern string, manager *Manager) {
	if mux == nil {
		return
	}
	if pattern == "" {
		pattern = "/"
	}
	if !strings.HasSuffix(pattern, "/") {
		pattern += "/"
	}
	mux.Handle(pattern, PublicHandler(manager, pattern))
}

// PublicHandler serves files from local disks configured on the manager.
// Non-local disks return 404 because they do not expose an OpenPath.
func PublicHandler(manager *Manager, urlPrefix string) http.Handler {
	prefix := "/" + strings.Trim(path.Clean("/"+strings.TrimSpace(urlPrefix)), "/")
	if prefix == "/" || prefix == "/." {
		prefix = ""
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if manager == nil {
			http.NotFound(w, r)
			return
		}

		requestPath := r.URL.Path
		if requestPath == "" {
			requestPath = r.URL.Path
		}
		if prefix != "" {
			if !strings.HasPrefix(requestPath, prefix+"/") && requestPath != prefix {
				http.NotFound(w, r)
				return
			}
			requestPath = strings.TrimPrefix(requestPath, prefix)
		}

		publicPath := strings.TrimPrefix(path.Clean("/"+requestPath), "/")
		if publicPath == "" || publicPath == "." {
			http.NotFound(w, r)
			return
		}
		localPath, err := manager.OpenPublicPath(publicPath)
		if err != nil {
			http.NotFound(w, r)
			return
		}

		file, err := os.Open(localPath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()

		info, err := file.Stat()
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, info.Name(), info.ModTime(), file)
	})
}
