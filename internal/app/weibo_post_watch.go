package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/xuekeven/weibo-assistant/internal/browser"
	"github.com/xuekeven/weibo-assistant/internal/config"
	"github.com/xuekeven/weibo-assistant/internal/notifier"
	"github.com/xuekeven/weibo-assistant/internal/store"
)

func runWeiboPostPoller(ctx context.Context, cfg config.Config, st *store.Store, target *historyPageTarget) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	nextPoll := time.Time{}
	for {
		if targetURL := target.Get(); targetURL != "" {
			manual, err := st.ClaimWeiboPostPoll(ctx, cfg.TargetWeiboUserID)
			if err != nil && ctx.Err() == nil {
				slog.Warn("claim manual Weibo poll failed", "error", err)
			}
			if manual || !time.Now().Before(nextPoll) {
				pollCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
				count, err := pollWeiboPosts(pollCtx, cfg, st, targetURL)
				cancel()
				if manual {
					if completeErr := st.CompleteWeiboPostPoll(ctx, cfg.TargetWeiboUserID, count, err); completeErr != nil {
						slog.Error("record manual Weibo poll completion failed", "error", completeErr)
					}
				}
				if err != nil {
					slog.Warn("poll watched Weibo posts failed", "uid", cfg.TargetWeiboUserID, "error", err)
					nextPoll = time.Now().Add(time.Minute)
				} else {
					slog.Info("watched Weibo posts checked", "uid", cfg.TargetWeiboUserID, "newPosts", count)
					nextPoll = time.Now().Add(cfg.TargetWeiboTimeGap)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runWeiboPostBackfillWorker(ctx context.Context, st *store.Store, target *historyPageTarget) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		if targetURL := target.Get(); targetURL != "" {
			job, err := st.ClaimWeiboPostBackfill(ctx)
			if err == nil {
				jobCtx, cancel := context.WithTimeout(ctx, 8*time.Minute)
				count, nextPage, exhausted, syncErr := backfillWeiboPosts(jobCtx, st, targetURL, job)
				cancel()
				if syncErr != nil {
					slog.Warn("watched Weibo backfill failed", "uid", job.AuthorUID, "error", syncErr)
					if markErr := st.FailWeiboPostBackfill(ctx, job.AuthorUID, syncErr); markErr != nil {
						slog.Error("record Weibo backfill failure failed", "error", markErr)
					}
				} else if markErr := st.CompleteWeiboPostBackfill(ctx, job.AuthorUID, nextPage, exhausted); markErr != nil {
					slog.Error("record Weibo backfill completion failed", "error", markErr)
				} else {
					slog.Info("watched Weibo backfill completed", "uid", job.AuthorUID, "newPosts", count, "nextPage", nextPage, "exhausted", exhausted)
				}
				continue
			} else if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
				slog.Warn("claim Weibo backfill failed", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func backfillWeiboPosts(ctx context.Context, st *store.Store, targetURL string, job store.WeiboPostBackfill) (int, int, bool, error) {
	inserted := 0
	nextPage := job.NextPage
	for page := job.NextPage; page < job.NextPage+5; page++ {
		posts, err := browser.FetchWeiboUserPosts(ctx, targetURL, job.AuthorUID, page)
		if err != nil {
			return inserted, nextPage, false, err
		}
		if len(posts) == 0 {
			return inserted, page, true, nil
		}
		batch := make([]store.WeiboPostParams, 0, len(posts))
		for _, post := range posts {
			batch = append(batch, store.WeiboPostParams{PostID: post.ID, MblogID: post.MblogID, AuthorUID: post.AuthorUID,
				AuthorName: post.AuthorName, Content: post.Content, PublishedAt: post.PublishedAt, IsRepost: post.IsRepost,
				RepostedPostID: post.RepostedPostID, RepostedAuthorUID: post.RepostedAuthorUID,
				RepostedAuthorName: post.RepostedAuthorName, RepostedContent: post.RepostedContent, Raw: post.Raw})
		}
		count, err := st.SaveWeiboPostBatch(ctx, job.AuthorUID, batch, false)
		if err != nil {
			return inserted, nextPage, false, err
		}
		inserted += count
		nextPage = page + 1
		if len(posts) < 20 {
			return inserted, nextPage, true, nil
		}
	}
	return inserted, nextPage, false, nil
}

func pollWeiboPosts(ctx context.Context, cfg config.Config, st *store.Store, targetURL string) (int, error) {
	var all []store.WeiboPostParams
	seen := make(map[string]bool)
	for page := 1; page <= 5; page++ {
		posts, err := browser.FetchWeiboUserPosts(ctx, targetURL, cfg.TargetWeiboUserID, page)
		if err != nil {
			return 0, err
		}
		if len(posts) == 0 {
			break
		}
		for _, post := range posts {
			if seen[post.ID] {
				continue
			}
			seen[post.ID] = true
			all = append(all, store.WeiboPostParams{
				PostID: post.ID, MblogID: post.MblogID, AuthorUID: post.AuthorUID, AuthorName: post.AuthorName,
				Content: post.Content, PublishedAt: post.PublishedAt, IsRepost: post.IsRepost,
				RepostedPostID: post.RepostedPostID, RepostedAuthorUID: post.RepostedAuthorUID,
				RepostedAuthorName: post.RepostedAuthorName, RepostedContent: post.RepostedContent, Raw: post.Raw,
			})
		}
		if len(posts) < 20 {
			break
		}
	}
	sortWeiboPostsOldestFirst(all)
	return st.SaveWeiboPostBatch(ctx, cfg.TargetWeiboUserID, all,
		cfg.WeworkRelayURL != "" && cfg.WeworkRelayAPIKey != "")
}

func sortWeiboPostsOldestFirst(posts []store.WeiboPostParams) {
	sort.Slice(posts, func(i, j int) bool {
		if posts[i].PublishedAt.Equal(posts[j].PublishedAt) {
			return posts[i].PostID < posts[j].PostID
		}
		return posts[i].PublishedAt.Before(posts[j].PublishedAt)
	})
}

func runWeiboPostNotificationWorker(ctx context.Context, cfg config.Config, st *store.Store, client *notifier.WeworkClient) {
	if cfg.WeworkRelayURL == "" || cfg.WeworkRelayAPIKey == "" {
		slog.Warn("watched Weibo post notifications disabled because WeCom relay is not configured")
		return
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		job, err := st.ClaimWeiboPostNotification(ctx)
		switch {
		case err == nil:
			if err := deliverWeiboPostNotification(ctx, st, client, job); err != nil {
				slog.Warn("watched Weibo post notification failed", "postID", job.WeiboPostID, "attempt", job.AttemptCount, "error", err)
				if markErr := st.FailWeiboPostNotification(ctx, job.PostID, job.AttemptCount, err); markErr != nil {
					slog.Error("record watched Weibo notification failure failed", "error", markErr)
				}
			}
			continue
		case !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil:
			slog.Warn("claim watched Weibo notification failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runWeiboPostSummaryWorker(ctx context.Context, st *store.Store) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		post, err := st.ClaimWeiboPostSummary(ctx)
		switch {
		case err == nil:
			aiCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
			summary, summaryErr := summarizeWeiboPost(aiCtx, post)
			cancel()
			if summaryErr == nil {
				summaryErr = st.CompleteWeiboPostSummary(ctx, post.PostID, summary)
			}
			if summaryErr != nil {
				slog.Warn("watched Weibo post summary failed", "postID", post.WeiboPostID, "error", summaryErr)
				if markErr := st.FailWeiboPostSummary(ctx, post.PostID, post.AttemptCount, summaryErr); markErr != nil {
					slog.Error("record watched Weibo summary failure failed", "error", markErr)
				}
			}
			continue
		case !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil:
			slog.Warn("claim watched Weibo summary failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func deliverWeiboPostNotification(ctx context.Context, st *store.Store, client *notifier.WeworkClient, job store.WeiboPostNotification) error {
	message := job.MessageText
	if message == "" {
		const summaryFallbackAttempt = 2
		aiCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		summary, err := summarizeWeiboPost(aiCtx, job)
		cancel()
		if err != nil {
			if job.AttemptCount < summaryFallbackAttempt {
				return err
			}
			slog.Warn("watched Weibo post AI summary unavailable; sending notification without analysis",
				"postID", job.WeiboPostID, "attempt", job.AttemptCount, "error", err)
			summary = "（AI 分析暂不可用，本条先发送微博原文；稍后可在「关注的人」页面重新分析。）"
		}
		message, err = renderNotificationTemplate("weibo_post_message.txt", notificationTemplateData{
			Author: firstText(job.AuthorName, job.AuthorUID), Original: weiboPostOriginal(job),
			PublishedAt: job.PublishedAt.In(shanghaiLocation()).Format("2006/01/02 15:04"),
			AISummary:   summary, URL: weiboPostURL(job),
		})
		if err != nil {
			return err
		}
		if err := st.SaveWeiboPostNotificationText(ctx, job.PostID, summary, message); err != nil {
			return err
		}
	}
	parts := splitWeComText(message, 1600)
	for index := job.SentParts; index < len(parts); index++ {
		part := parts[index]
		if len(parts) > 1 {
			part = fmt.Sprintf("（%d/%d）\n%s", index+1, len(parts), part)
		}
		if _, err := client.SendTextWithIdempotency(ctx, part, fmt.Sprintf("weibo-post-%d-%d", job.PostID, index+1)); err != nil {
			return err
		}
		if err := st.MarkWeiboPostNotificationPart(ctx, job.PostID, index+1); err != nil {
			return err
		}
	}
	return st.CompleteWeiboPostNotification(ctx, job.PostID)
}

func weiboPostOriginal(job store.WeiboPostNotification) string {
	content := strings.TrimSpace(job.Content)
	if !job.IsRepost {
		if content == "" {
			return "（这条微博没有文字正文；图片和视频内容当前未解析。）"
		}
		return content
	}
	if content == "" {
		content = "（无转发附言）"
	}
	return content + "\n\n转发自 @" + firstText(job.RepostedAuthorName, job.RepostedAuthorUID) + "：\n" + job.RepostedContent
}

func weiboPostURL(job store.WeiboPostNotification) string {
	return "https://weibo.com/" + job.AuthorUID + "/" + firstText(job.MblogID, job.WeiboPostID)
}

func firstText(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return "未知"
}

func splitWeComText(value string, maxBytes int) []string {
	var parts []string
	var current strings.Builder
	for _, char := range value {
		if current.Len()+utf8.RuneLen(char) > maxBytes && current.Len() > 0 {
			parts = append(parts, current.String())
			current.Reset()
		}
		current.WriteRune(char)
	}
	if current.Len() > 0 {
		parts = append(parts, current.String())
	}
	return parts
}
