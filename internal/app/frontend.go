package app

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func frontendFileHandler(distDir string) (http.Handler, error) {
	info, err := os.Stat(distDir)
	if err != nil {
		return nil, fmt.Errorf("frontend dist directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("frontend dist path is not a directory: %s", distDir)
	}
	files := http.FileServer(http.Dir(distDir))
	index := filepath.Join(distDir, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			files.ServeHTTP(w, r)
			return
		}
		cleaned := path.Clean("/" + r.URL.Path)
		target := filepath.Join(distDir, filepath.FromSlash(strings.TrimPrefix(cleaned, "/")))
		if info, err := os.Stat(target); err == nil {
			if !info.IsDir() {
				files.ServeHTTP(w, r)
				return
			}
			if _, err := os.Stat(filepath.Join(target, "index.html")); err == nil {
				files.ServeHTTP(w, r)
				return
			}
		}
		if strings.HasPrefix(cleaned, "/assets/") {
			files.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, index)
	}), nil
}
