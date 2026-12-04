package browser

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/joho/godotenv"
)

func TestFetchWatchedWeiboPostsAgainstLoggedInBrowser(t *testing.T) {
	if os.Getenv("WEIBO_POSTS_INTEGRATION") != "1" {
		t.Skip("set WEIBO_POSTS_INTEGRATION=1 to use the running logged-in browser")
	}
	_ = godotenv.Load("../../.env")
	uid := os.Getenv("TARGET_WEIBO_USER_ID")
	if uid == "" {
		t.Fatal("TARGET_WEIBO_USER_ID is empty")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	target, probe := getCurrentPageProbe(ctx, 9222)
	if target.WebSocketDebuggerURL == "" {
		t.Fatalf("chat tab unavailable: %s", probe.Status)
	}
	longTextCount, repostCount := 0, 0
	total := 0
	for page := 1; page <= 5; page++ {
		posts, err := FetchWeiboUserPosts(ctx, target.WebSocketDebuggerURL, uid, page)
		if err != nil {
			t.Fatalf("page %d: %v", page, err)
		}
		total += len(posts)
		for _, post := range posts {
			if post.AuthorUID != uid || post.ID == "" || post.PublishedAt.IsZero() {
				t.Fatalf("invalid post identity or time: id=%q author=%q", post.ID, post.AuthorUID)
			}
			var meta struct {
				IsLongText bool `json:"isLongText"`
			}
			_ = json.Unmarshal(post.Raw, &meta)
			if meta.IsLongText {
				longTextCount++
			}
			if post.IsRepost {
				repostCount++
			}
		}
		if len(posts) < 20 {
			break
		}
	}
	t.Logf("parsed %d posts from watched user (%d reposts, %d long texts)", total, repostCount, longTextCount)
}
