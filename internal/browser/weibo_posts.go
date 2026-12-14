package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type WeiboPost struct {
	ID                 string
	MblogID            string
	AuthorUID          string
	AuthorName         string
	Content            string
	PublishedAt        time.Time
	IsRepost           bool
	RepostedPostID     string
	RepostedAuthorUID  string
	RepostedAuthorName string
	RepostedContent    string
	IsLongText         bool
	RepostedIsLongText bool
	RepostedMblogID    string
	Raw                json.RawMessage
}

var weiboHTMLTag = regexp.MustCompile(`<[^>]+>`)

// FetchWeiboUserPosts uses the existing chat tab only to read its cookies; it
// never navigates that tab or changes the group WebSocket connection.
func FetchWeiboUserPosts(ctx context.Context, chatDebuggerURL, uid string, page int) ([]WeiboPost, error) {
	if chatDebuggerURL == "" || uid == "" || page < 1 {
		return nil, errors.New("chat debugger URL, user UID and positive page are required")
	}
	endpoint := fmt.Sprintf("https://weibo.com/ajax/statuses/mymblog?uid=%s&page=%d&feature=0", url.QueryEscape(uid), page)
	client, err := newCDPClient(ctx, chatDebuggerURL)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	body, err := fetchWeiboJSON(ctx, client, endpoint, uid)
	if err != nil {
		return nil, err
	}
	posts, err := ParseWeiboUserPosts(body, uid)
	if err != nil {
		return nil, err
	}
	for index := range posts {
		if posts[index].IsLongText {
			content, err := fetchWeiboLongText(ctx, client, posts[index].MblogID, uid)
			if err != nil {
				// A single post whose full text is unavailable (e.g. a deleted or
				// restricted original post) must not discard the whole batch and
				// block every newer post. Keep the summary text from the list API.
				slog.Warn("Weibo long text unavailable; keeping summary text", "postID", posts[index].ID, "mblogID", posts[index].MblogID, "error", err)
			} else {
				posts[index].Content = content
			}
		}
		if posts[index].RepostedIsLongText {
			content, err := fetchWeiboLongText(ctx, client, posts[index].RepostedMblogID, uid)
			if err != nil {
				slog.Warn("reposted Weibo long text unavailable; keeping summary text", "postID", posts[index].ID, "repostedMblogID", posts[index].RepostedMblogID, "error", err)
			} else {
				posts[index].RepostedContent = content
			}
		}
	}
	return posts, nil
}

func fetchWeiboJSON(ctx context.Context, client *cdpClient, endpoint, uid string) ([]byte, error) {
	var cookies struct {
		Cookies []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"cookies"`
	}
	if err := client.call(ctx, "Network.getCookies", map[string]any{"urls": []string{"https://weibo.com/", endpoint}}, &cookies); err != nil {
		return nil, fmt.Errorf("read Weibo login cookies: %w", err)
	}
	if len(cookies.Cookies) == 0 {
		return nil, errors.New("no Weibo login cookies available for posts")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	for _, cookie := range cookies.Cookies {
		request.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	}
	request.Header.Set("Accept", "application/json, text/plain, */*")
	request.Header.Set("Referer", "https://weibo.com/u/"+uid)
	request.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Weibo posts returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 5<<20))
	if err != nil {
		return nil, err
	}
	return body, nil
}

func fetchWeiboLongText(ctx context.Context, client *cdpClient, mblogID, uid string) (string, error) {
	if mblogID == "" {
		return "", errors.New("missing mblog ID for long text")
	}
	body, err := fetchWeiboJSON(ctx, client, "https://weibo.com/ajax/statuses/longtext?id="+url.QueryEscape(mblogID), uid)
	if err != nil {
		return "", err
	}
	var result struct {
		OK   int `json:"ok"`
		Data struct {
			Content string `json:"longTextContent"`
			Raw     string `json:"longTextContent_raw"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", err
	}
	if result.OK != 1 {
		return "", errors.New("Weibo long text API reported failure")
	}
	content := cleanWeiboText(firstNonEmpty(result.Data.Raw, result.Data.Content))
	if content == "" {
		return "", errors.New("Weibo long text response is empty")
	}
	return content, nil
}

func ParseWeiboUserPosts(body []byte, expectedUID string) ([]WeiboPost, error) {
	var response struct {
		OK   int `json:"ok"`
		Data struct {
			List []json.RawMessage `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("decode Weibo posts: %w", err)
	}
	if response.OK != 1 {
		return nil, errors.New("Weibo posts API reported failure or login required")
	}
	if response.Data.List == nil {
		return nil, errors.New("Weibo posts API returned no list")
	}
	posts := make([]WeiboPost, 0, len(response.Data.List))
	for _, raw := range response.Data.List {
		var item struct {
			ID         json.Number `json:"id"`
			IDStr      string      `json:"idstr"`
			MblogID    string      `json:"mblogid"`
			TextRaw    string      `json:"text_raw"`
			Text       string      `json:"text"`
			IsLongText bool        `json:"isLongText"`
			CreatedAt  string      `json:"created_at"`
			User       struct {
				ID         json.Number `json:"id"`
				IDStr      string      `json:"idstr"`
				ScreenName string      `json:"screen_name"`
			} `json:"user"`
			RetweetedStatus *struct {
				ID         json.Number `json:"id"`
				IDStr      string      `json:"idstr"`
				TextRaw    string      `json:"text_raw"`
				Text       string      `json:"text"`
				IsLongText bool        `json:"isLongText"`
				MblogID    string      `json:"mblogid"`
				User       struct {
					ID         json.Number `json:"id"`
					IDStr      string      `json:"idstr"`
					ScreenName string      `json:"screen_name"`
				} `json:"user"`
			} `json:"retweeted_status"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, fmt.Errorf("decode Weibo post: %w", err)
		}
		id := firstNonEmpty(item.IDStr, item.ID.String())
		uid := firstNonEmpty(item.User.IDStr, item.User.ID.String())
		if id == "" || uid != expectedUID {
			continue
		}
		published, err := time.Parse(time.RubyDate, item.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("parse Weibo post %s time: %w", id, err)
		}
		post := WeiboPost{ID: id, MblogID: item.MblogID, AuthorUID: uid, AuthorName: item.User.ScreenName,
			Content: cleanWeiboText(firstNonEmpty(item.TextRaw, item.Text)), IsLongText: item.IsLongText,
			PublishedAt: published, Raw: append(json.RawMessage(nil), raw...)}
		if item.RetweetedStatus != nil {
			post.IsRepost = true
			post.RepostedPostID = firstNonEmpty(item.RetweetedStatus.IDStr, item.RetweetedStatus.ID.String())
			post.RepostedAuthorUID = firstNonEmpty(item.RetweetedStatus.User.IDStr, item.RetweetedStatus.User.ID.String())
			post.RepostedAuthorName = item.RetweetedStatus.User.ScreenName
			post.RepostedContent = cleanWeiboText(firstNonEmpty(item.RetweetedStatus.TextRaw, item.RetweetedStatus.Text))
			post.RepostedIsLongText = item.RetweetedStatus.IsLongText
			post.RepostedMblogID = item.RetweetedStatus.MblogID
		}
		posts = append(posts, post)
	}
	return posts, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func cleanWeiboText(value string) string {
	value = strings.ReplaceAll(value, "<br />", "\n")
	value = strings.ReplaceAll(value, "<br/>", "\n")
	value = strings.ReplaceAll(value, "<br>", "\n")
	return strings.TrimSpace(html.UnescapeString(weiboHTMLTag.ReplaceAllString(value, "")))
}
