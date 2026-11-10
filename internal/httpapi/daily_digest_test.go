package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/xuekeven/weibo-assistant/internal/config"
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
