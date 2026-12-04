package app

import (
	"fmt"
	"net/http"
	"os"
)

func frontendFileHandler(distDir string) (http.Handler, error) {
	info, err := os.Stat(distDir)
	if err != nil {
		return nil, fmt.Errorf("frontend dist directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("frontend dist path is not a directory: %s", distDir)
	}
	return http.FileServer(http.Dir(distDir)), nil
}
