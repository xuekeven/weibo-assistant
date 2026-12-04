package browser

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestImageMetadataRequestURL(t *testing.T) {
	rawURL := imageMetadataRequestURL("5322532208255108", "__callback")
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "https" || parsed.Host != "upload.api.weibo.com" || parsed.Path != "/2/mss/meta_query.json" {
		t.Fatalf("unexpected metadata URL: %s", rawURL)
	}
	query := parsed.Query()
	if query.Get("fid") != "5322532208255108" || query.Get("source") != "209678993" || query.Get("callback") != "__callback" {
		t.Fatalf("unexpected metadata query: %v", query)
	}
	if query.Get("replace") != "false" {
		t.Fatalf("replace = %q, want false", query.Get("replace"))
	}
}

func TestImageMetadataCallbackName(t *testing.T) {
	first, err := imageMetadataCallbackName()
	if err != nil {
		t.Fatal(err)
	}
	second, err := imageMetadataCallbackName()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, "__weiboAssistantImage_") || first == second {
		t.Fatalf("unexpected callback names: %q %q", first, second)
	}
}

func TestNewImageMetadataHTTPErrorIncludesWeiboError(t *testing.T) {
	err := newImageMetadataHTTPError(403, "Forbidden", `{"error":"auth failed! auth by Null spi!","error_code":40302}`)
	if got := err.Error(); got != "weibo image metadata returned HTTP 403 (error 40302): auth failed! auth by Null spi!" {
		t.Fatalf("unexpected error: %s", got)
	}
	if !IsImageMetadataForbidden(err) || !IsImageMetadataForbidden(fmt.Errorf("wrapped: %w", err)) {
		t.Fatal("403 metadata errors must remain identifiable when wrapped")
	}
}

func TestNewImageMetadataHTTPErrorFallsBackToStatus(t *testing.T) {
	err := newImageMetadataHTTPError(503, "Service Unavailable", "not json")
	if got := err.Error(); got != "weibo image metadata returned HTTP 503 Service Unavailable" {
		t.Fatalf("unexpected error: %s", got)
	}
	if IsImageMetadataForbidden(err) {
		t.Fatal("503 must not be classified as a 403")
	}
}

func TestOriginalWeiboImageURLUsesOriginEndpoint(t *testing.T) {
	raw := "https://upload.api.weibo.com/2/mss/msget_thumbnail?fid=5321448476379671&high=240&width=240&size=192,240"
	got := OriginalWeiboImageURL(raw)
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != "/2/mss/msget" {
		t.Fatalf("path = %q, want original endpoint", parsed.Path)
	}
	query := parsed.Query()
	if query.Get("fid") != "5321448476379671" || query.Get("source") != "209678993" || query.Get("imageType") != "origin" {
		t.Fatalf("unexpected original query: %v", query)
	}
	if query.Has("size") || query.Has("width") || query.Has("high") {
		t.Fatalf("thumbnail dimensions leaked into original URL: %v", query)
	}
}

func TestOriginalWeiboImageURLPreservesSource(t *testing.T) {
	raw := "https://upload.api.weibo.com/2/mss/msget?fid=42&source=custom&imageType=small"
	got := OriginalWeiboImageURL(raw)
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("source") != "custom" || parsed.Query().Get("imageType") != "origin" {
		t.Fatalf("unexpected original query: %v", parsed.Query())
	}
}

func TestOriginalWeiboImageURLLeavesOtherURLsUnchanged(t *testing.T) {
	raw := "https://example.com/photo.jpg?width=240"
	if got := OriginalWeiboImageURL(raw); got != raw {
		t.Fatalf("got %q, want %q", got, raw)
	}
}
