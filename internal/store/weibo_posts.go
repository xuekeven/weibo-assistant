package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type WeiboPostParams struct {
	PostID, MblogID, AuthorUID, AuthorName, Content                        string
	PublishedAt                                                            time.Time
	IsRepost                                                               bool
	RepostedPostID, RepostedAuthorUID, RepostedAuthorName, RepostedContent string
	Raw                                                                    json.RawMessage
}

type WeiboPostNotification struct {
	PostID                                                 int64
	WeiboPostID, MblogID, AuthorUID, AuthorName, Content   string
	PublishedAt                                            time.Time
	IsRepost                                               bool
	RepostedContent, RepostedAuthorUID, RepostedAuthorName string
	AISummary, MessageText                                 string
	SentParts, AttemptCount                                int
}

type WatchedWeiboURL struct {
	ShortURL string `json:"shortUrl,omitempty"`
	LongURL  string `json:"longUrl,omitempty"`
	Title    string `json:"title,omitempty"`
	Icon     string `json:"icon,omitempty"`
}

type WatchedWeiboPost struct {
	ID                  int64             `json:"id"`
	WeiboPostID         string            `json:"weiboPostId"`
	AuthorUID           string            `json:"authorUid"`
	AuthorName          string            `json:"authorName"`
	AvatarURL           string            `json:"avatarUrl"`
	Content             string            `json:"content"`
	ContentHTML         string            `json:"contentHtml,omitempty"`
	PublishedAt         time.Time         `json:"publishedAt"`
	NotificationSentAt  *time.Time        `json:"notificationSentAt,omitempty"`
	IsRepost            bool              `json:"isRepost"`
	RepostedAuthorName  string            `json:"repostedAuthorName,omitempty"`
	RepostedContent     string            `json:"repostedContent,omitempty"`
	RepostedContentHTML string            `json:"repostedContentHtml,omitempty"`
	URLs                []WatchedWeiboURL `json:"urls,omitempty"`
	RepostedURLs        []WatchedWeiboURL `json:"repostedUrls,omitempty"`
	URL                 string            `json:"url"`
	AISummary           string            `json:"aiSummary,omitempty"`
	AISummaryStatus     string            `json:"aiSummaryStatus"`
}

type WatchedWeiboAuthor struct {
	UID        string    `json:"uid"`
	Name       string    `json:"name"`
	AvatarURL  string    `json:"avatarUrl"`
	LastPostAt time.Time `json:"lastPostAt"`
	PostCount  int       `json:"postCount"`
}

func (s *Store) ListWatchedWeiboAuthors(ctx context.Context) ([]WatchedWeiboAuthor, error) {
	rows, err := s.pool.Query(ctx, `
		select author_uid,
		       (array_agg(coalesce(nullif(author_name,''),author_uid) order by published_at desc,id desc))[1],
		       (array_agg(split_part(coalesce(raw #>> '{user,avatar_hd}',raw #>> '{user,avatar_large}',''),'?',1)
		                  order by published_at desc,id desc))[1],
		       max(published_at),count(*)::int
		from weibo_posts group by author_uid order by max(published_at) desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	authors := []WatchedWeiboAuthor{}
	for rows.Next() {
		var author WatchedWeiboAuthor
		if err := rows.Scan(&author.UID, &author.Name, &author.AvatarURL, &author.LastPostAt, &author.PostCount); err != nil {
			return nil, err
		}
		authors = append(authors, author)
	}
	return authors, rows.Err()
}

func (s *Store) ListWatchedWeiboPostDays(ctx context.Context, uid string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `select distinct to_char((published_at at time zone 'Asia/Shanghai')::date,'YYYY-MM-DD') as day
		from weibo_posts where author_uid=$1 order by day`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	days := []string{}
	for rows.Next() {
		var day string
		if err := rows.Scan(&day); err != nil {
			return nil, err
		}
		days = append(days, day)
	}
	return days, rows.Err()
}

type WeiboPostBackfill struct {
	AuthorUID string `json:"authorUid"`
	Status    string `json:"status"`
	NextPage  int    `json:"nextPage"`
	LastError string `json:"lastError,omitempty"`
}

type WeiboPostPoll struct {
	Status      string     `json:"status"`
	RequestedAt *time.Time `json:"requestedAt,omitempty"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
	LastError   string     `json:"lastError,omitempty"`
	NewPosts    int        `json:"newPosts"`
}

func (s *Store) GetWeiboPostPoll(ctx context.Context, uid string) (WeiboPostPoll, error) {
	var poll WeiboPostPoll
	err := s.pool.QueryRow(ctx, `select poll_status,poll_requested_at,poll_completed_at,coalesce(poll_last_error,''),poll_new_posts
		from weibo_post_watch_state where author_uid=$1`, uid).Scan(
		&poll.Status, &poll.RequestedAt, &poll.CompletedAt, &poll.LastError, &poll.NewPosts)
	return poll, err
}

func (s *Store) QueueWeiboPostPoll(ctx context.Context, uid string) (WeiboPostPoll, error) {
	_, err := s.pool.Exec(ctx, `update weibo_post_watch_state
		set poll_status='pending',poll_requested_at=now(),poll_completed_at=null,poll_last_error=null,poll_new_posts=0
		where author_uid=$1 and poll_status not in ('pending','running')`, uid)
	if err != nil {
		return WeiboPostPoll{}, err
	}
	return s.GetWeiboPostPoll(ctx, uid)
}

func (s *Store) ClaimWeiboPostPoll(ctx context.Context, uid string) (bool, error) {
	result, err := s.pool.Exec(ctx, `update weibo_post_watch_state set poll_status='running'
		where author_uid=$1 and (poll_status='pending' or
		(poll_status='running' and poll_requested_at < now()-interval '3 minutes'))`, uid)
	return result.RowsAffected() > 0, err
}

func (s *Store) CompleteWeiboPostPoll(ctx context.Context, uid string, count int, pollErr error) error {
	status, lastError := "complete", ""
	if pollErr != nil {
		status, lastError = "failed", pollErr.Error()
	}
	_, err := s.pool.Exec(ctx, `update weibo_post_watch_state
		set poll_status=$2,poll_completed_at=now(),poll_last_error=$3,poll_new_posts=$4
		where author_uid=$1`, uid, status, lastError, count)
	return err
}

func (s *Store) GetWeiboPostBackfill(ctx context.Context, uid string) (WeiboPostBackfill, error) {
	var job WeiboPostBackfill
	err := s.pool.QueryRow(ctx, `select author_uid,backfill_status,backfill_next_page,coalesce(backfill_last_error,'')
		from weibo_post_watch_state where author_uid=$1`, uid).Scan(&job.AuthorUID, &job.Status, &job.NextPage, &job.LastError)
	return job, err
}

func (s *Store) QueueWeiboPostBackfill(ctx context.Context, uid string) (WeiboPostBackfill, error) {
	_, err := s.pool.Exec(ctx, `update weibo_post_watch_state
		set backfill_status='pending',backfill_last_error=null,backfill_updated_at=now()
		where author_uid=$1 and backfill_status in ('idle','complete','failed')`, uid)
	if err != nil {
		return WeiboPostBackfill{}, err
	}
	return s.GetWeiboPostBackfill(ctx, uid)
}

func (s *Store) ClaimWeiboPostBackfill(ctx context.Context) (WeiboPostBackfill, error) {
	var job WeiboPostBackfill
	err := s.pool.QueryRow(ctx, `update weibo_post_watch_state
		set backfill_status='running',backfill_updated_at=now()
		where author_uid=(select author_uid from weibo_post_watch_state
			where backfill_status='pending' or (backfill_status='running' and backfill_updated_at<now()-interval '10 minutes')
			order by backfill_updated_at limit 1 for update skip locked)
		returning author_uid,backfill_status,backfill_next_page,coalesce(backfill_last_error,'')`).Scan(
		&job.AuthorUID, &job.Status, &job.NextPage, &job.LastError)
	return job, err
}

func (s *Store) CompleteWeiboPostBackfill(ctx context.Context, uid string, nextPage int, exhausted bool) error {
	status := "complete"
	if exhausted {
		status = "exhausted"
	}
	_, err := s.pool.Exec(ctx, `update weibo_post_watch_state set backfill_status=$2,backfill_next_page=$3,
		backfill_last_error=null,backfill_updated_at=now() where author_uid=$1`, uid, status, nextPage)
	return err
}

func (s *Store) FailWeiboPostBackfill(ctx context.Context, uid string, failure error) error {
	_, err := s.pool.Exec(ctx, `update weibo_post_watch_state set backfill_status='failed',
		backfill_last_error=$2,backfill_updated_at=now() where author_uid=$1`, uid, failure.Error())
	return err
}

func (s *Store) ListWatchedWeiboPosts(ctx context.Context, uid, day string, limit int, beforePublishedAt *time.Time, beforeID int64) ([]WatchedWeiboPost, error) {
	cursorTime := time.Time{}
	if beforePublishedAt != nil {
		cursorTime = *beforePublishedAt
	}
	rows, err := s.pool.Query(ctx, `
		select p.id,p.weibo_post_id,p.author_uid,coalesce(p.author_name,''),
		       split_part(coalesce(p.raw #>> '{user,avatar_hd}',p.raw #>> '{user,avatar_large}',''),'?',1),
		       p.content,coalesce(p.raw->>'text',''),coalesce(p.raw->'url_struct','[]'::jsonb)::text,p.published_at,p.is_repost,coalesce(p.reposted_author_name,''),coalesce(p.reposted_content,''),coalesce(p.raw->'retweeted_status'->>'text',''),coalesce(p.raw->'retweeted_status'->'url_struct','[]'::jsonb)::text,
		       n.sent_at,
		       'https://weibo.com/'||p.author_uid||'/'||coalesce(nullif(p.mblog_id,''),p.weibo_post_id),
		       coalesce(nullif(s.summary,''),nullif(n.ai_summary,''),''),
		       coalesce(s.status,case when nullif(n.ai_summary,'') is not null then 'completed'
		            when n.post_id is not null then 'pending' else 'not_requested' end)
		from weibo_posts p
		left join weibo_post_notifications n on n.post_id=p.id
		left join weibo_post_summaries s on s.post_id=p.id
		where p.author_uid=$1 and ($2='' or (p.published_at at time zone 'Asia/Shanghai')::date=$2::date)
		  and ($4=false or (p.published_at,p.id) < ($5,$6))
		order by p.published_at desc,p.id desc limit $3`, uid, day, limit, beforePublishedAt != nil, cursorTime, beforeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	posts := make([]WatchedWeiboPost, 0)
	for rows.Next() {
		var post WatchedWeiboPost
		var urlsJSON, repostedURLsJSON string
		if err := rows.Scan(&post.ID, &post.WeiboPostID, &post.AuthorUID, &post.AuthorName, &post.AvatarURL,
			&post.Content, &post.ContentHTML, &urlsJSON, &post.PublishedAt, &post.IsRepost, &post.RepostedAuthorName, &post.RepostedContent, &post.RepostedContentHTML, &repostedURLsJSON, &post.NotificationSentAt,
			&post.URL, &post.AISummary, &post.AISummaryStatus); err != nil {
			return nil, err
		}
		post.URLs = parseWatchedWeiboURLs(urlsJSON)
		post.RepostedURLs = parseWatchedWeiboURLs(repostedURLsJSON)
		posts = append(posts, post)
	}
	return posts, rows.Err()
}

type rawWeiboURL struct {
	ShortURL string `json:"short_url"`
	LongURL  string `json:"long_url"`
	Title    string `json:"url_title"`
	Icon     string `json:"url_type_pic"`
}

func parseWatchedWeiboURLs(source string) []WatchedWeiboURL {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" || trimmed == "[]" {
		return nil
	}
	var values []rawWeiboURL
	if err := json.Unmarshal([]byte(trimmed), &values); err != nil {
		return nil
	}
	result := make([]WatchedWeiboURL, 0, len(values))
	for _, value := range values {
		if value.ShortURL == "" && value.LongURL == "" {
			continue
		}
		result = append(result, WatchedWeiboURL{ShortURL: value.ShortURL, LongURL: value.LongURL, Title: value.Title, Icon: value.Icon})
	}
	return result
}

// Store a complete fetched batch atomically. The first successful batch for a
// user is the baseline; subsequent newly inserted posts become notifications.
func (s *Store) SaveWeiboPostBatch(ctx context.Context, uid string, posts []WeiboPostParams, notify bool) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var initialized bool
	if err := tx.QueryRow(ctx, `select exists(select 1 from weibo_post_watch_state where author_uid=$1)`, uid).Scan(&initialized); err != nil {
		return 0, err
	}
	inserted := 0
	for _, post := range posts {
		var id int64
		var isNew bool
		err := tx.QueryRow(ctx, `
			insert into weibo_posts (weibo_post_id,mblog_id,author_uid,author_name,content,published_at,is_repost,reposted_post_id,reposted_author_uid,reposted_author_name,reposted_content,raw)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
			on conflict (weibo_post_id) do update set
				mblog_id=excluded.mblog_id,author_name=excluded.author_name,content=excluded.content,published_at=excluded.published_at,
				is_repost=excluded.is_repost,reposted_post_id=excluded.reposted_post_id,reposted_author_uid=excluded.reposted_author_uid,
				reposted_author_name=excluded.reposted_author_name,reposted_content=excluded.reposted_content,raw=excluded.raw
			where weibo_posts.content is distinct from excluded.content
			   or weibo_posts.reposted_content is distinct from excluded.reposted_content
			returning id,(xmax = 0)`,
			post.PostID, post.MblogID, post.AuthorUID, post.AuthorName, post.Content, post.PublishedAt,
			post.IsRepost, post.RepostedPostID, post.RepostedAuthorUID, post.RepostedAuthorName, post.RepostedContent, post.Raw).Scan(&id, &isNew)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if !isNew {
			continue
		}
		inserted++
		if initialized && notify {
			if _, err := tx.Exec(ctx, `insert into weibo_post_notifications (post_id) values ($1) on conflict do nothing`, id); err != nil {
				return 0, err
			}
		}
	}
	_, err = tx.Exec(ctx, `insert into weibo_post_watch_state (author_uid) values ($1)
		on conflict (author_uid) do update set last_checked_at=now()`, uid)
	if err != nil {
		return 0, err
	}
	return inserted, tx.Commit(ctx)
}

func (s *Store) ClaimWeiboPostNotification(ctx context.Context) (WeiboPostNotification, error) {
	var job WeiboPostNotification
	err := s.pool.QueryRow(ctx, `
		with due as (
			select n.post_id from weibo_post_notifications n
			join weibo_posts p on p.id=n.post_id
			where ((n.status in ('pending','retry') and n.next_attempt_at<=now())
			   or (n.status='processing' and n.updated_at<now()-interval '30 minutes'))
			  and not exists (
				select 1 from weibo_post_notifications older
				join weibo_posts older_post on older_post.id=older.post_id
				where older_post.author_uid=p.author_uid
				  and older.status in ('pending','retry','processing')
				  and (older_post.published_at,older.post_id)<(p.published_at,n.post_id)
			  )
			order by p.published_at, n.post_id limit 1 for update of n skip locked
		), claimed as (
			update weibo_post_notifications n set status='processing', attempt_count=attempt_count+1, updated_at=now()
			from due where n.post_id=due.post_id
			returning n.post_id,n.ai_summary,n.message_text,n.sent_parts,n.attempt_count
		)
		select c.post_id,p.weibo_post_id,coalesce(p.mblog_id,''),p.author_uid,coalesce(p.author_name,''),p.content,p.published_at,
		       p.is_repost,coalesce(p.reposted_content,''),coalesce(p.reposted_author_uid,''),coalesce(p.reposted_author_name,''),
		       coalesce(c.ai_summary,''),coalesce(c.message_text,''),c.sent_parts,c.attempt_count
		from claimed c join weibo_posts p on p.id=c.post_id`).Scan(
		&job.PostID, &job.WeiboPostID, &job.MblogID, &job.AuthorUID, &job.AuthorName, &job.Content, &job.PublishedAt,
		&job.IsRepost, &job.RepostedContent, &job.RepostedAuthorUID, &job.RepostedAuthorName, &job.AISummary, &job.MessageText, &job.SentParts, &job.AttemptCount)
	return job, err
}

func (s *Store) SaveWeiboPostNotificationText(ctx context.Context, id int64, summary, message string) error {
	_, err := s.pool.Exec(ctx, `update weibo_post_notifications set ai_summary=$2,message_text=$3,updated_at=now() where post_id=$1`, id, summary, message)
	return err
}

func (s *Store) MarkWeiboPostNotificationPart(ctx context.Context, id int64, parts int) error {
	_, err := s.pool.Exec(ctx, `update weibo_post_notifications set sent_parts=$2,updated_at=now() where post_id=$1`, id, parts)
	return err
}

func (s *Store) CompleteWeiboPostNotification(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `update weibo_post_notifications set status='sent',sent_at=now(),updated_at=now(),last_error=null where post_id=$1`, id)
	return err
}

func (s *Store) FailWeiboPostNotification(ctx context.Context, id int64, attempt int, failure error) error {
	status := "retry"
	if attempt >= 8 {
		status = "failed"
	}
	backoff := time.Duration(1<<min(attempt, 6)) * time.Minute
	_, err := s.pool.Exec(ctx, `update weibo_post_notifications set status=$2,next_attempt_at=now()+($3*interval '1 second'),last_error=$4,updated_at=now() where post_id=$1`,
		id, status, int(backoff.Seconds()), failure.Error())
	return err
}

func (s *Store) ClaimWeiboPostSummary(ctx context.Context) (WeiboPostNotification, error) {
	var post WeiboPostNotification
	err := s.pool.QueryRow(ctx, `
		with due as (
			select post_id from weibo_post_summaries
			where (status in ('pending','retry') and next_attempt_at<=now())
			   or (status='processing' and updated_at<now()-interval '12 minutes')
			order by next_attempt_at, post_id limit 1 for update skip locked
		), claimed as (
			update weibo_post_summaries s
			set status='processing',attempt_count=attempt_count+1,updated_at=now()
			from due where s.post_id=due.post_id
			returning s.post_id,s.attempt_count
		)
		select p.id,p.weibo_post_id,coalesce(p.mblog_id,''),p.author_uid,coalesce(p.author_name,''),p.content,p.published_at,
		       p.is_repost,coalesce(p.reposted_content,''),coalesce(p.reposted_author_uid,''),coalesce(p.reposted_author_name,''),c.attempt_count
		from claimed c join weibo_posts p on p.id=c.post_id`).Scan(
		&post.PostID, &post.WeiboPostID, &post.MblogID, &post.AuthorUID, &post.AuthorName, &post.Content, &post.PublishedAt,
		&post.IsRepost, &post.RepostedContent, &post.RepostedAuthorUID, &post.RepostedAuthorName, &post.AttemptCount)
	return post, err
}

// QueueWeiboPostReanalysis schedules one saved post without touching its notification.
// A completed summary remains visible until the replacement is ready.
func (s *Store) QueueWeiboPostReanalysis(ctx context.Context, id int64, authorUID string) (bool, error) {
	var queuedID int64
	err := s.pool.QueryRow(ctx, `
		insert into weibo_post_summaries (post_id,status,attempt_count,next_attempt_at,last_error,updated_at)
		select id,'pending',0,now(),null,now() from weibo_posts where id=$1 and author_uid=$2
		on conflict (post_id) do update set status='pending',attempt_count=0,
			next_attempt_at=now(),last_error=null,updated_at=now()
		where weibo_post_summaries.status not in ('pending','processing')
		returning post_id`, id, authorUID).Scan(&queuedID)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	var exists bool
	if err := s.pool.QueryRow(ctx, `select exists(select 1 from weibo_posts where id=$1 and author_uid=$2)`, id, authorUID).Scan(&exists); err != nil {
		return false, err
	}
	if !exists {
		return false, pgx.ErrNoRows
	}
	return false, nil
}

func (s *Store) CompleteWeiboPostSummary(ctx context.Context, id int64, summary string) error {
	_, err := s.pool.Exec(ctx, `update weibo_post_summaries
		set status='completed',summary=$2,last_error=null,updated_at=now() where post_id=$1`, id, summary)
	return err
}

func (s *Store) FailWeiboPostSummary(ctx context.Context, id int64, attempt int, failure error) error {
	status := "retry"
	if attempt >= 5 {
		status = "failed"
	}
	backoff := time.Duration(1<<min(attempt, 6)) * time.Minute
	_, err := s.pool.Exec(ctx, `update weibo_post_summaries
		set status=$2,next_attempt_at=now()+($3*interval '1 second'),last_error=$4,updated_at=now()
		where post_id=$1`, id, status, int(backoff.Seconds()), failure.Error())
	return err
}
