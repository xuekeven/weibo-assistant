package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var dailyDigestFilename = regexp.MustCompile(`^weibo-digest-(\d{4}-\d{2}-\d{2})\.(png|json)$`)

const dailyDigestTemplateStart = "2026-12-01"

type dailyDigestView struct {
	Date         string `json:"date"`
	SourceDate   string `json:"sourceDate"`
	Group        string `json:"group"`
	MessageCount int    `json:"messageCount"`
	Sections     []struct {
		Category string   `json:"category"`
		Items    []string `json:"items"`
	} `json:"sections"`
}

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
		if len(match) == 3 && validDigestDate(match[1]) &&
			((match[1] < dailyDigestTemplateStart && match[2] == "png") ||
				(match[1] >= dailyDigestTemplateStart && match[2] == "json")) {
			dates = append(dates, match[1])
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dates)))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"dates": dates})
}

func (s *Server) handleDailyDigestImage(w http.ResponseWriter, r *http.Request) {
	path, err := s.dailyDigestImagePath(r.PathValue("date"))
	if errors.Is(err, os.ErrNotExist) {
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

func (s *Server) handleDailyDigestView(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	if !validDigestDate(date) || date < dailyDigestTemplateStart {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(s.dailyDigestDir, "weibo-digest-"+date+".json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	if info.Size() > 64<<10 {
		writeError(w, http.StatusRequestEntityTooLarge, errors.New("日报内容过大"))
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	var view dailyDigestView
	if err := json.Unmarshal(data, &view); err != nil || view.Date != date || view.Group == "" || view.MessageCount < 0 {
		writeError(w, http.StatusUnprocessableEntity, errors.New("日报内容格式无效"))
		return
	}
	reportDay, _ := time.Parse("2006-01-02", date)
	if view.SourceDate != reportDay.AddDate(0, 0, -1).Format("2006-01-02") {
		writeError(w, http.StatusUnprocessableEntity, errors.New("日报消息日期无效"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) dailyDigestImagePath(date string) (string, error) {
	if !validDigestDate(date) || date >= dailyDigestTemplateStart {
		return "", os.ErrNotExist
	}
	path := filepath.Join(s.dailyDigestDir, "weibo-digest-"+date+".png")
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", os.ErrNotExist
	}
	return path, nil
}

func (s *Server) handleSendDailyDigest(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Requested-With") != "XMLHttpRequest" {
		writeError(w, http.StatusForbidden, errors.New("仅允许从页面发起企微发送"))
		return
	}
	if s.notifier == nil || strings.TrimSpace(s.cfg.WeworkRelayToUser) == "" ||
		strings.Contains(strings.ToLower(s.cfg.WeworkRelayToUser), "@all") {
		writeError(w, http.StatusServiceUnavailable, errors.New("未配置企微个人接收人"))
		return
	}
	date := r.PathValue("date")
	if !validDigestDate(date) {
		http.NotFound(w, r)
		return
	}
	if date < dailyDigestTemplateStart {
		path, err := s.dailyDigestImagePath(date)
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		image, err := os.ReadFile(path)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		if len(image) > 20<<20 {
			writeError(w, http.StatusRequestEntityTooLarge, errors.New("日报图片超过 20 MB"))
			return
		}
		if len(image) < 8 || string(image[:8]) != "\x89PNG\r\n\x1a\n" {
			writeError(w, http.StatusUnprocessableEntity, errors.New("日报图片不是有效的 PNG"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		if _, err := s.notifier.SendImageBytes(ctx, fmt.Sprintf("weibo-digest-%s.png", date), image); err != nil {
			writeError(w, http.StatusBadGateway, fmt.Errorf("企微发送失败: %w", err))
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
		return
	}
	path := filepath.Join(s.dailyDigestDir, "weibo-digest-"+date+".txt")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, errors.New("该日期尚无文字版日报"))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	content, err := os.ReadFile(path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if len(content) > 32<<10 {
		writeError(w, http.StatusRequestEntityTooLarge, errors.New("日报文字超过 32 KB"))
		return
	}
	parts := strings.Split(string(content), "\n\f\n")
	for _, part := range parts {
		if strings.TrimSpace(part) == "" || len([]byte(part)) > 1800 {
			writeError(w, http.StatusUnprocessableEntity, errors.New("日报文字格式无效"))
			return
		}
	}
	if len(parts) == 0 {
		writeError(w, http.StatusUnprocessableEntity, errors.New("日报文字为空"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	for _, part := range parts {
		if _, err := s.notifier.SendText(ctx, part); err != nil {
			writeError(w, http.StatusBadGateway, fmt.Errorf("企微发送失败: %w", err))
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}
