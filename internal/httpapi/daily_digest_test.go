package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/xuekeven/weibo-assistant/internal/config"
	"github.com/xuekeven/weibo-assistant/internal/notifier"
	"github.com/xuekeven/weibo-assistant/internal/store"
)

type fakeDailyDigests struct{ items map[string]store.DailyDigest }

func (f *fakeDailyDigests) ListDailyDigestDates(context.Context) ([]string, error) {
	dates := []string{}
	for date, item := range f.items {
		if len(item.View) > 0 {
			dates = append(dates, date)
		}
	}
	return dates, nil
}
func (f *fakeDailyDigests) GetDailyDigest(_ context.Context, date string) (store.DailyDigest, error) {
	item, ok := f.items[date]
	if !ok {
		return store.DailyDigest{}, pgx.ErrNoRows
	}
	return item, nil
}
func (f *fakeDailyDigests) SaveDailyDigest(_ context.Context, p store.SaveDailyDigestParams) error {
	item := f.items[p.Date]
	item.Date = p.Date
	if len(p.Summary) > 0 {
		item.Summary = p.Summary
	}
	if len(p.View) > 0 {
		item.View = p.View
	}
	if p.TextMessages != nil {
		item.TextMessages = p.TextMessages
	}
	f.items[p.Date] = item
	return nil
}
func (f *fakeDailyDigests) MarkDailyDigestSent(_ context.Context, date string) error {
	item := f.items[date]
	now := time.Now()
	item.SentAt = &now
	item.SendCount++
	f.items[date] = item
	return nil
}

func TestDailyDigestDatabaseOnly(t *testing.T) {
	s := NewServer(config.Config{}, nil, nil)
	f := &fakeDailyDigests{items: map[string]store.DailyDigest{}}
	s.dailyDigests = f
	view := `{"date":"2026-12-05","sourceDate":"2026-12-04","group":"群","messageCount":1,"sections":[]}`
	body := `{"summary":{"schemaVersion":5},"view":` + view + `,"textMessages":["日报内容"]}`
	put := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/daily-digests/2026-12-05/state", bytes.NewBufferString(body))
	req.RemoteAddr = "127.0.0.1:1234"
	s.Handler().ServeHTTP(put, req)
	if put.Code != http.StatusOK {
		t.Fatalf("put: %d %s", put.Code, put.Body.String())
	}
	for _, path := range []string{"/api/daily-digests/2026-12-05/state", "/api/daily-digests/2026-12-05"} {
		response := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "127.0.0.1:1234"
		s.Handler().ServeHTTP(response, req)
		if response.Code != http.StatusOK {
			t.Errorf("GET %s: %d %s", path, response.Code, response.Body.String())
		}
	}
	list := httptest.NewRecorder()
	s.Handler().ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/api/daily-digests", nil))
	var result struct {
		Dates []string `json:"dates"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Dates, []string{"2026-12-05"}) {
		t.Fatalf("dates=%v", result.Dates)
	}
	mark := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/daily-digests/2026-12-05/mark-sent", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	s.Handler().ServeHTTP(mark, req)
	if mark.Code != http.StatusOK || f.items["2026-12-05"].SendCount != 1 {
		t.Fatalf("mark: %d %s", mark.Code, mark.Body.String())
	}
	forbidden := httptest.NewRequest(http.MethodPut, "/api/daily-digests/2026-12-05/state", bytes.NewBufferString(body))
	forbidden.RemoteAddr = "192.0.2.1:1234"
	response := httptest.NewRecorder()
	s.Handler().ServeHTTP(response, forbidden)
	if response.Code != http.StatusForbidden {
		t.Fatalf("remote write: %d", response.Code)
	}
	missing := httptest.NewRecorder()
	s.Handler().ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/api/daily-digests/2026-11-30", nil))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("old image date: %d", missing.Code)
	}
}

func TestSendDailyDigestUsesDatabaseText(t *testing.T) {
	requests := 0
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var body struct {
			Content string `json:"content"`
			ToUser  string `json:"touser"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Content != "日报内容" || body.ToUser != "xuekai" {
			t.Errorf("relay body: %+v", body)
		}
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer relay.Close()
	cfg := config.Config{WeworkRelayURL: relay.URL, WeworkRelayAPIKey: "test-key", WeworkRelayToUser: "xuekai"}
	s := NewServer(cfg, nil, notifier.NewWeworkClient(cfg.WeworkRelayURL, cfg.WeworkRelayAPIKey, "", cfg.WeworkRelayToUser))
	f := &fakeDailyDigests{items: map[string]store.DailyDigest{"2026-12-01": {Date: "2026-12-01", TextMessages: []string{"日报内容"}}}}
	s.dailyDigests = f
	response := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/daily-digests/2026-12-01/send", nil)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	s.Handler().ServeHTTP(response, req)
	if response.Code != http.StatusOK || requests != 1 || f.items["2026-12-01"].SendCount != 1 {
		t.Fatalf("send: %d %s requests=%d", response.Code, response.Body.String(), requests)
	}
}
