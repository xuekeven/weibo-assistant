package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/xuekeven/weibo-assistant/internal/config"
	"github.com/xuekeven/weibo-assistant/internal/notifier"
)

func TestDailyDigestEndpointsOnlyExposeDatedImages(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{
		"weibo-digest-2026-11-09.png": "new image",
		"weibo-digest-2026-10-24.png": "old image",
		"weibo-digest-2026-13-40.png": "invalid date",
		"notes.txt":                   "private",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "notes.txt"), filepath.Join(dir, "weibo-digest-2026-11-08.png")); err != nil {
		t.Fatal(err)
	}
	server := NewServer(config.Config{}, nil, nil)
	server.dailyDigestDir = dir

	list := httptest.NewRecorder()
	server.Handler().ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/api/daily-digests", nil))
	if list.Code != http.StatusOK {
		t.Fatalf("list status = %d: %s", list.Code, list.Body.String())
	}
	var result struct {
		Dates []string `json:"dates"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if want := []string{"2026-11-09", "2026-10-24"}; !reflect.DeepEqual(result.Dates, want) {
		t.Fatalf("dates = %v, want %v", result.Dates, want)
	}

	for _, test := range []struct {
		date   string
		status int
		body   string
	}{
		{"2026-11-09", http.StatusOK, "new image"},
		{"2026-11-08", http.StatusNotFound, ""},
		{"2026-13-40", http.StatusNotFound, ""},
		{"2026-11-07", http.StatusNotFound, ""},
	} {
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/daily-digests/"+test.date+"/image", nil))
		if response.Code != test.status {
			t.Errorf("image %s status = %d, want %d", test.date, response.Code, test.status)
		}
		if test.body != "" && response.Body.String() != test.body {
			t.Errorf("image %s body = %q", test.date, response.Body.String())
		}
	}
}

func TestSendDailyDigestToConfiguredPerson(t *testing.T) {
	image := []byte("\x89PNG\r\n\x1a\nimage")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "weibo-digest-2026-11-17.png"), image, 0o600); err != nil {
		t.Fatal(err)
	}
	requests := 0
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPost || r.URL.Path != "/wework/send/message" {
			t.Errorf("relay request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected relay authorization")
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
		}
		if r.FormValue("touser") != "xuekai" {
			t.Errorf("touser = %q", r.FormValue("touser"))
		}
		file, _, err := r.FormFile("media")
		if err != nil {
			t.Error(err)
		} else {
			defer file.Close()
			content, readErr := io.ReadAll(file)
			if readErr != nil || !bytes.Equal(content, image) {
				t.Errorf("relay image mismatch: %v", readErr)
			}
		}
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer relay.Close()
	cfg := config.Config{WeworkRelayURL: relay.URL, WeworkRelayAPIKey: "test-key", WeworkRelayToUser: "xuekai"}
	server := NewServer(cfg, nil, notifier.NewWeworkClient(cfg.WeworkRelayURL, cfg.WeworkRelayAPIKey, "", cfg.WeworkRelayToUser))
	server.dailyDigestDir = dir

	for _, test := range []struct {
		date   string
		status int
	}{
		{"2026-11-17", http.StatusOK},
		{"2026-11-16", http.StatusNotFound},
		{"2026-13-40", http.StatusNotFound},
	} {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/daily-digests/"+test.date+"/send", nil)
		request.Header.Set("X-Requested-With", "XMLHttpRequest")
		server.Handler().ServeHTTP(response, request)
		if response.Code != test.status {
			t.Errorf("send %s status = %d, want %d: %s", test.date, response.Code, test.status, response.Body.String())
		}
	}
	if requests != 1 {
		t.Errorf("relay requests = %d, want 1", requests)
	}

	server.cfg.WeworkRelayToUser = ""
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/daily-digests/2026-11-17/send", nil)
	request.Header.Set("X-Requested-With", "XMLHttpRequest")
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable || requests != 1 {
		t.Fatalf("unconfigured recipient status = %d, relay requests = %d", response.Code, requests)
	}

	response = httptest.NewRecorder()
	server.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/daily-digests/2026-11-17/send", nil))
	if response.Code != http.StatusForbidden || requests != 1 {
		t.Fatalf("untrusted request status = %d, relay requests = %d", response.Code, requests)
	}
}
