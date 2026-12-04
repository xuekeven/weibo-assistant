package app

import (
	"context"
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
		Author: "tombkeeper", Original: "微博原文", AISummary: "原文大意", URL: "https://weibo.com/1401527553/example",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"tombkeeper", "微博原文", "原文大意", "https://weibo.com/1401527553/example"} {
		if !strings.Contains(message, text) {
			t.Fatalf("notification misses %q", text)
		}
	}
}
