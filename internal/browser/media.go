package browser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
)

// FetchAuthenticatedImage downloads a protected Weibo image using cookies from the logged-in chat tab.
func FetchAuthenticatedImage(ctx context.Context, debugPort int, rawURL string, maxBytes int64) ([]byte, string, error) {
	target, _ := getCurrentPageProbe(ctx, debugPort)
	if target.WebSocketDebuggerURL == "" {
		return nil, "", errors.New("logged-in Weibo chat page is unavailable")
	}
	client, err := newCDPClient(ctx, target.WebSocketDebuggerURL)
	if err != nil {
		return nil, "", err
	}
	defer client.Close()
	var result struct {
		Cookies []struct {
			Name  string
			Value string
		}
	}
	if err := client.call(ctx, "Network.getCookies", map[string]any{"urls": []string{rawURL}}, &result); err != nil {
		return nil, "", fmt.Errorf("read Weibo cookies: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	for _, cookie := range result.Cookies {
		req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	}
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
	req.Header.Set("Referer", "https://api.weibo.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, "", fmt.Errorf("Weibo image returned HTTP %d", response.StatusCode)
	}
	var data []byte
	if maxBytes > 0 {
		data, err = io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	} else {
		data, err = io.ReadAll(response.Body)
	}
	if err != nil {
		return nil, "", err
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, "", errors.New("Weibo image is too large")
	}
	contentType := http.DetectContentType(data)
	if isHEIC(data) {
		data, err = convertHEICToJPEG(ctx, data, maxBytes)
		if err != nil {
			return nil, "", err
		}
		contentType = "image/jpeg"
	}
	if !strings.HasPrefix(contentType, "image/") {
		return nil, "", errors.New("Weibo response is not an image")
	}
	return data, contentType, nil
}

func isHEIC(data []byte) bool {
	if len(data) < 12 || string(data[4:8]) != "ftyp" {
		return false
	}
	brand := string(data[8:12])
	return brand == "heic" || brand == "heix" || brand == "hevc" || brand == "hevx" || brand == "mif1"
}

func convertHEICToJPEG(ctx context.Context, data []byte, maxBytes int64) ([]byte, error) {
	input, err := os.CreateTemp("", "weibo-image-*.heic")
	if err != nil {
		return nil, fmt.Errorf("create HEIC input: %w", err)
	}
	inputPath := input.Name()
	outputPath := inputPath + ".jpg"
	defer os.Remove(inputPath)
	defer os.Remove(outputPath)
	if _, err := input.Write(data); err != nil {
		input.Close()
		return nil, fmt.Errorf("write HEIC input: %w", err)
	}
	if err := input.Close(); err != nil {
		return nil, fmt.Errorf("close HEIC input: %w", err)
	}
	if output, err := exec.CommandContext(ctx, "heif-convert", "-q", "88", inputPath, outputPath).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("convert HEIC: %w: %.256s", err, strings.TrimSpace(string(output)))
	}
	converted, err := os.ReadFile(outputPath)
	if err != nil {
		return nil, fmt.Errorf("read converted image: %w", err)
	}
	if maxBytes > 0 && int64(len(converted)) > maxBytes {
		return nil, errors.New("converted image is too large")
	}
	return converted, nil
}

// OriginalWeiboImageURL converts the thumbnail URLs returned by Weibo's
// metadata API into the authenticated original-image endpoint. Other URLs are
// returned unchanged.
func OriginalWeiboImageURL(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return strings.TrimSpace(rawURL)
	}
	if !strings.HasSuffix(parsed.Path, "/msget_thumbnail") && !strings.HasSuffix(parsed.Path, "/msget") {
		return strings.TrimSpace(rawURL)
	}
	fid := strings.TrimSpace(parsed.Query().Get("fid"))
	if fid == "" {
		return strings.TrimSpace(rawURL)
	}
	source := strings.TrimSpace(parsed.Query().Get("source"))
	if source == "" {
		source = "209678993"
	}
	parsed.Path = "/2/mss/msget"
	query := url.Values{}
	query.Set("fid", fid)
	query.Set("source", source)
	query.Set("imageType", "origin")
	parsed.RawQuery = query.Encode()
	parsed.Fragment = ""
	return parsed.String()
}

const imageMetadataEndpoint = "https://upload.api.weibo.com/2/mss/meta_query.json"

type imageMetadataResponse struct {
	Thumbnail240 string `json:"thumbnail_240"`
	Error        string `json:"error"`
	ErrorCode    int    `json:"error_code"`
}

type ImageMetadataHTTPError struct {
	Status int
	Detail string
}

func (err *ImageMetadataHTTPError) Error() string { return err.Detail }

func IsImageMetadataForbidden(err error) bool {
	var httpErr *ImageMetadataHTTPError
	return errors.As(err, &httpErr) && httpErr.Status == http.StatusForbidden
}

// FetchImageThumbnailURL uses the already logged-in Weibo page to resolve an
// image fid. The metadata endpoint is JSONP-only in the chat page, so a script
// element is used instead of fetch to keep the request inside the browser's
// authenticated session without being blocked by CORS.
func FetchImageThumbnailURL(ctx context.Context, webSocketDebuggerURL string, fid string) (string, string, error) {
	fid = strings.TrimSpace(fid)
	if fid == "" {
		return "", "", errors.New("image fid is required")
	}
	if strings.TrimSpace(webSocketDebuggerURL) == "" {
		return "", "", errors.New("chat page debugger URL is required")
	}

	callback, err := imageMetadataCallbackName()
	if err != nil {
		return "", "", err
	}
	requestURL := imageMetadataRequestURL(fid, callback)
	callbackJSON, _ := json.Marshal(callback)
	requestURLJSON, _ := json.Marshal(requestURL)
	expression := fmt.Sprintf(`new Promise((resolve, reject) => {
		const callbackName = %s;
		const requestURL = %s;
		const script = document.createElement('script');
		let timer;
		const cleanup = () => {
			if (timer) clearTimeout(timer);
			delete window[callbackName];
			script.remove();
		};
		window[callbackName] = (payload) => {
			cleanup();
			resolve(payload);
		};
		script.onerror = () => {
			cleanup();
			reject(new Error('Weibo image metadata request failed'));
		};
		timer = setTimeout(() => {
			cleanup();
			reject(new Error('Weibo image metadata request timed out'));
		}, 8000);
		script.src = requestURL;
		document.head.appendChild(script);
	})`, string(callbackJSON), string(requestURLJSON))

	client, err := newCDPClient(ctx, webSocketDebuggerURL)
	if err != nil {
		return "", "", err
	}
	defer client.Close()
	if err := client.call(ctx, "Network.enable", map[string]any{}, nil); err != nil {
		return "", requestURL, fmt.Errorf("enable network diagnostics: %w", err)
	}

	var metadata imageMetadataResponse
	if err := client.evaluatePromise(ctx, expression, &metadata); err != nil {
		if responseErr := imageMetadataNetworkError(ctx, client, requestURL); responseErr != nil {
			return "", requestURL, fmt.Errorf("fetch image metadata for fid %s: %w", fid, responseErr)
		}
		return "", requestURL, fmt.Errorf("fetch image metadata for fid %s: %w", fid, err)
	}
	if metadata.Error != "" {
		if metadata.ErrorCode == 40302 {
			return "", requestURL, &ImageMetadataHTTPError{Status: http.StatusForbidden, Detail: fmt.Sprintf("weibo image metadata error %d: %s", metadata.ErrorCode, metadata.Error)}
		}
		return "", requestURL, fmt.Errorf("weibo image metadata error %d: %s", metadata.ErrorCode, metadata.Error)
	}
	thumbnail := strings.TrimSpace(metadata.Thumbnail240)
	if thumbnail == "" {
		return "", requestURL, fmt.Errorf("weibo image metadata for fid %s has no thumbnail_240", fid)
	}
	return thumbnail, requestURL, nil
}

func imageMetadataNetworkError(ctx context.Context, client *cdpClient, requestURL string) error {
	var response struct {
		RequestID string `json:"requestId"`
		Response  struct {
			URL        string `json:"url"`
			Status     int    `json:"status"`
			StatusText string `json:"statusText"`
		} `json:"response"`
	}
	for index := len(client.pending) - 1; index >= 0; index-- {
		envelope := client.pending[index]
		if envelope.Method != "Network.responseReceived" || json.Unmarshal(envelope.Params, &response) != nil {
			continue
		}
		if response.Response.URL != requestURL {
			continue
		}
		body, _ := getNetworkResponseBody(ctx, client, response.RequestID)
		return newImageMetadataHTTPError(response.Response.Status, response.Response.StatusText, body)
	}
	return nil
}

func newImageMetadataHTTPError(status int, statusText string, body string) error {
	var payload imageMetadataResponse
	if json.Unmarshal([]byte(strings.TrimSpace(body)), &payload) == nil && payload.Error != "" {
		if payload.ErrorCode != 0 {
			return &ImageMetadataHTTPError{Status: status, Detail: fmt.Sprintf("weibo image metadata returned HTTP %d (error %d): %s", status, payload.ErrorCode, payload.Error)}
		}
		return &ImageMetadataHTTPError{Status: status, Detail: fmt.Sprintf("weibo image metadata returned HTTP %d: %s", status, payload.Error)}
	}
	statusText = strings.TrimSpace(statusText)
	if statusText != "" {
		return &ImageMetadataHTTPError{Status: status, Detail: fmt.Sprintf("weibo image metadata returned HTTP %d %s", status, statusText)}
	}
	return &ImageMetadataHTTPError{Status: status, Detail: fmt.Sprintf("weibo image metadata returned HTTP %d", status)}
}

func imageMetadataRequestURL(fid string, callback string) string {
	query := url.Values{
		"source":   {"209678993"},
		"fid":      {strings.TrimSpace(fid)},
		"replace":  {"false"},
		"callback": {callback},
	}
	return imageMetadataEndpoint + "?" + query.Encode()
}

func imageMetadataCallbackName() (string, error) {
	value := make([]byte, 8)
	if _, err := rand.Read(value); err != nil {
		return "", fmt.Errorf("generate image metadata callback: %w", err)
	}
	return "__weiboAssistantImage_" + hex.EncodeToString(value), nil
}
