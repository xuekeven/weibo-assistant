package httpapi

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

var dailyDigestFilename = regexp.MustCompile(`^weibo-digest-(\d{4}-\d{2}-\d{2})\.png$`)

func validDigestDate(value string) bool {
	date, err := time.Parse("2006-01-02", value)
	return err == nil && date.Format("2006-01-02") == value
}

func (s *Server) handleListDailyDigests(w http.ResponseWriter, _ *http.Request) {
	entries, err := os.ReadDir(s.dailyDigestDir)
	if errors.Is(err, os.ErrNotExist) {
		writeJSON(w, http.StatusOK, map[string]any{"dates": []string{}})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	dates := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		match := dailyDigestFilename.FindStringSubmatch(entry.Name())
		if len(match) == 2 && validDigestDate(match[1]) {
			dates = append(dates, match[1])
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dates)))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"dates": dates})
}

func (s *Server) handleDailyDigestImage(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	if !validDigestDate(date) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(s.dailyDigestDir, "weibo-digest-"+date+".png")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, path)
}
