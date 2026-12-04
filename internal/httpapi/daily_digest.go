package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/xuekeven/weibo-assistant/internal/store"
)

type dailyDigestRepository interface {
	ListDailyDigestDates(context.Context) ([]string, error)
	GetDailyDigest(context.Context, string) (store.DailyDigest, error)
	SaveDailyDigest(context.Context, store.SaveDailyDigestParams) error
	MarkDailyDigestSent(context.Context, string) error
}

func (s *Server) digestFromDB(ctx context.Context, date string) (store.DailyDigest, error) {
	if s.dailyDigests == nil {
		return store.DailyDigest{}, pgx.ErrNoRows
	}
	return s.dailyDigests.GetDailyDigest(ctx, date)
}

func localDigestRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && net.ParseIP(host).IsLoopback()
}

func (s *Server) handleGetDailyDigestState(w http.ResponseWriter, r *http.Request) {
	if !localDigestRequest(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	date := r.PathValue("date")
	if !validDigestDate(date) {
		http.NotFound(w, r)
		return
	}
	digest, err := s.digestFromDB(r.Context(), date)
	if errors.Is(err, pgx.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, digest)
}

func (s *Server) handlePutDailyDigestState(w http.ResponseWriter, r *http.Request) {
	if !localDigestRequest(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	date := r.PathValue("date")
	if !validDigestDate(date) {
		http.NotFound(w, r)
		return
	}
	if s.dailyDigests == nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	var input struct {
		Summary      json.RawMessage `json:"summary"`
		View         json.RawMessage `json:"view"`
		TextMessages []string        `json:"textMessages"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if len(input.Summary) == 0 && len(input.View) == 0 && input.TextMessages == nil {
		http.Error(w, "empty digest", http.StatusBadRequest)
		return
	}
	if len(input.Summary) > 0 && (!json.Valid(input.Summary) || input.Summary[0] != '{') {
		http.Error(w, "invalid summary", http.StatusBadRequest)
		return
	}
	if len(input.View) > 0 {
		var view dailyDigestView
		if json.Unmarshal(input.View, &view) != nil || view.Date != date || view.Group == "" || view.MessageCount < 0 {
			http.Error(w, "invalid view", http.StatusBadRequest)
			return
		}
		reportDay, _ := time.Parse("2006-01-02", date)
		if view.SourceDate != reportDay.AddDate(0, 0, -1).Format("2006-01-02") {
			http.Error(w, "invalid source date", http.StatusBadRequest)
			return
		}
	}
	if input.TextMessages != nil {
		if len(input.TextMessages) == 0 {
			http.Error(w, "empty text", http.StatusBadRequest)
			return
		}
		total := 0
		for _, part := range input.TextMessages {
			total += len(part)
			if strings.TrimSpace(part) == "" || len(part) > 1800 {
				http.Error(w, "invalid text part", http.StatusBadRequest)
				return
			}
		}
		if total > 32<<10 {
			http.Error(w, "text too large", http.StatusRequestEntityTooLarge)
			return
		}
	}
	if err := s.dailyDigests.SaveDailyDigest(r.Context(), store.SaveDailyDigestParams{Date: date, Summary: input.Summary, View: input.View, TextMessages: input.TextMessages}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

func (s *Server) handleMarkDailyDigestSent(w http.ResponseWriter, r *http.Request) {
	if !localDigestRequest(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	date := r.PathValue("date")
	if !validDigestDate(date) {
		http.NotFound(w, r)
		return
	}
	digest, err := s.digestFromDB(r.Context(), date)
	if errors.Is(err, pgx.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if len(digest.TextMessages) == 0 {
		http.Error(w, "digest text missing", http.StatusConflict)
		return
	}
	if err := s.dailyDigests.MarkDailyDigestSent(r.Context(), date); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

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

func (s *Server) handleListDailyDigests(w http.ResponseWriter, r *http.Request) {
	dates := []string{}
	if s.dailyDigests != nil {
		var err error
		dates, err = s.dailyDigests.ListDailyDigestDates(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"dates": dates})
}

func (s *Server) handleDailyDigestView(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	if !validDigestDate(date) {
		http.NotFound(w, r)
		return
	}
	digest, err := s.digestFromDB(r.Context(), date)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && len(digest.View) == 0) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	var view dailyDigestView
	if err := json.Unmarshal(digest.View, &view); err != nil || view.Date != date || view.Group == "" || view.MessageCount < 0 {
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

func (s *Server) handleSendDailyDigest(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Requested-With") != "XMLHttpRequest" {
		writeError(w, http.StatusForbidden, errors.New("仅允许从页面发起企微发送"))
		return
	}
	if s.notifier == nil || strings.TrimSpace(s.cfg.WeworkRelayToUser) == "" || strings.Contains(strings.ToLower(s.cfg.WeworkRelayToUser), "@all") {
		writeError(w, http.StatusServiceUnavailable, errors.New("未配置企微个人接收人"))
		return
	}
	date := r.PathValue("date")
	if !validDigestDate(date) {
		http.NotFound(w, r)
		return
	}
	digest, err := s.digestFromDB(r.Context(), date)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && len(digest.TextMessages) == 0) {
		writeError(w, http.StatusNotFound, errors.New("该日期尚无文字版日报"))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	for _, part := range digest.TextMessages {
		if strings.TrimSpace(part) == "" || len(part) > 1800 {
			writeError(w, http.StatusUnprocessableEntity, errors.New("日报文字格式无效"))
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	for _, part := range digest.TextMessages {
		if _, err := s.notifier.SendText(ctx, part); err != nil {
			writeError(w, http.StatusBadGateway, fmt.Errorf("企微发送失败: %w", err))
			return
		}
	}
	if err := s.dailyDigests.MarkDailyDigestSent(r.Context(), date); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}
