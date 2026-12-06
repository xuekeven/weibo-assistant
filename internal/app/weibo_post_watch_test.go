package app

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xuekeven/weibo-assistant/internal/store"
)

func TestWeiboPostOriginalIncludesRepostedText(t *testing.T) {
	job := store.WeiboPostNotification{Content: "转发评论", IsRepost: true, RepostedAuthorName: "原作者", RepostedContent: "被转发原文"}
	if got := weiboPostOriginal(job); got != "转发评论\n\n转发自 @原作者：\n被转发原文" {
		t.Fatal(got)
	}
}

func TestSortWeiboPostsOldestFirst(t *testing.T) {
	start := time.Date(2026, 12, 6, 12, 30, 0, 0, time.FixedZone("CST", 8*60*60))
	posts := []store.WeiboPostParams{
		{PostID: "B", PublishedAt: start.Add(13 * time.Minute)},
		{PostID: "C", PublishedAt: start},
		{PostID: "A", PublishedAt: start},
	}
	sortWeiboPostsOldestFirst(posts)
	for index, want := range []string{"A", "C", "B"} {
		if posts[index].PostID != want {
			t.Fatalf("post %d: got %s, want %s", index, posts[index].PostID, want)
		}
	}
}

func TestWatchedWeiboAIIntegration(t *testing.T) {
	if os.Getenv("WEIBO_POST_AI_INTEGRATION") != "1" {
		t.Skip("set WEIBO_POST_AI_INTEGRATION=1 to call Codex")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	summary, err := summarizeWeiboPost(ctx, store.WeiboPostNotification{
		AuthorName: "测试用户", Content: "今天试用了一个办公软件，觉得界面很顺手。", PublishedAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary, "相关行业：") || strings.Contains(summary, "原文大意") {
		t.Fatalf("unexpected AI summary: %q", summary)
	}
}

func TestFormatWeiboPostAIResultListsIndustriesAndAssets(t *testing.T) {
	var result weiboPostAIResult
	if err := json.Unmarshal([]byte(`{"industries":["智能驾驶：车载算力需求可能增加","汽车零部件：相关供应链可能受益"],"stocks":[{"market":"美股","kind":"ETF","name":"示例基金","ticker":"TEST","reason":"跟踪相关行业"}]}`), &result); err != nil {
		t.Fatal(err)
	}
	got := formatWeiboPostAIResult(result)
	for _, want := range []string{"相关行业：\n- 智能驾驶：", "\n- 汽车零部件：", "股票候选：\n- 美股ETF：示例基金（TEST）—跟踪相关行业"} {
		if !strings.Contains(got, want) {
			t.Fatalf("summary %q misses %q", got, want)
		}
	}
	if got := formatWeiboPostAIResult(weiboPostAIResult{}); got != "相关行业：无\n股票候选：无" {
		t.Fatalf("empty result: %q", got)
	}
}

func TestWeComTextSplitKeepsAllRunes(t *testing.T) {
	original := strings.Repeat("微博原文", 800)
	parts := splitWeComText(original, 1600)
	if len(parts) < 2 || strings.Join(parts, "") != original {
		t.Fatal("text split lost content")
	}
	for _, part := range parts {
		if len([]byte(part)) > 1600 {
			t.Fatal("WeCom part too long")
		}
	}
}

func TestWatchedWeiboNotificationTemplateRendersAllSections(t *testing.T) {
	message, err := renderNotificationTemplate("weibo_post_message.txt", notificationTemplateData{
		Author: "tombkeeper", PublishedAt: "2026/12/07 12:43", Original: "微博原文", AISummary: "原文大意", URL: "https://weibo.com/1401527553/example",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"tombkeeper", "发博时间：2026/12/07 12:43", "微博原文", "原文大意", "https://weibo.com/1401527553/example"} {
		if !strings.Contains(message, text) {
			t.Fatalf("notification misses %q", text)
		}
	}
}
