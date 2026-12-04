package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type MediaResolutionJob struct {
	ID            int64
	MessageID     int64
	AttachmentID  int64
	FID           string
	Status        string
	AttemptCount  int
	MaxAttempts   int
	NextAttemptAt time.Time
	LastError     string
}

// EnqueueMediaResolutionForMessage creates the first durable job for each
// unresolved image fid. Terminal jobs are only retried by an explicit request.
func (s *Store) EnqueueMediaResolutionForMessage(ctx context.Context, messageID int64) (int64, error) {
	return s.enqueueMediaResolutionForMessage(ctx, messageID, false)
}

// RetryMediaResolutionForMessage creates a fresh job for unresolved fids whose
// latest attempt has failed.
func (s *Store) RetryMediaResolutionForMessage(ctx context.Context, messageID int64) (int64, error) {
	return s.enqueueMediaResolutionForMessage(ctx, messageID, true)
}

func (s *Store) enqueueMediaResolutionForMessage(ctx context.Context, messageID int64, retryFailed bool) (int64, error) {
	command, err := s.pool.Exec(ctx, `
		insert into media_resolution_jobs (message_id, attachment_id, fid)
		select attachment.message_id, attachment.id, btrim(fid.value)
		  from weibo_message_attachments attachment
		 cross join lateral jsonb_array_elements_text(
		       case
		         when jsonb_typeof(coalesce(attachment.meta, '{}'::jsonb)->'fids') = 'array'
		         then attachment.meta->'fids'
		         else '[]'::jsonb
		       end
		 ) as fid(value)
		 where attachment.message_id = $1
		   and attachment.attachment_type = 'image'
		   and coalesce(attachment.url, '') = ''
		   and btrim(fid.value) <> ''
		   and (
		         not exists (
		           select 1
		             from media_resolution_jobs previous
		            where previous.attachment_id = attachment.id
		              and previous.fid = btrim(fid.value)
		         )
		         or (
		           $2
		           and (
		             select previous.status
		               from media_resolution_jobs previous
		              where previous.attachment_id = attachment.id
		                and previous.fid = btrim(fid.value)
		              order by previous.created_at desc, previous.id desc
		              limit 1
		           ) = 'failed'
		         )
		       )
		on conflict (attachment_id, fid) where status in ('pending', 'running') do nothing
	`, messageID, retryFailed)
	if err != nil {
		return 0, err
	}
	queued := command.RowsAffected()
	if queued > 0 {
		s.notifyRealtimeBestEffort(ctx, RealtimeEvent{Type: "message_updated", MessageID: messageID})
	}
	return queued, nil
}

func (s *Store) ClaimMediaResolution(ctx context.Context, staleAfter time.Duration) (MediaResolutionJob, error) {
	if staleAfter <= 0 {
		staleAfter = 2 * time.Minute
	}
	return scanMediaResolutionJob(s.pool.QueryRow(ctx, `
		with candidate as (
		  select id
		    from media_resolution_jobs
		   where (status = 'pending' and next_attempt_at <= now())
		      or (status = 'running' and locked_at < now() - ($1 * interval '1 millisecond'))
		   order by next_attempt_at, created_at, id
		   for update skip locked
		   limit 1
		)
		update media_resolution_jobs job
		   set status = 'running', attempt_count = attempt_count + 1,
		       locked_at = now(), updated_at = now()
		  from candidate
		 where job.id = candidate.id
		returning job.id, job.message_id, job.attachment_id, job.fid, job.status,
		          job.attempt_count, job.max_attempts, job.next_attempt_at,
		          coalesce(job.last_error, '')
	`, staleAfter.Milliseconds()))
}

func (s *Store) CompleteMediaResolution(ctx context.Context, id int64) error {
	command, err := s.pool.Exec(ctx, `
		update media_resolution_jobs
		   set status = 'completed', locked_at = null, completed_at = now(),
		       last_error = null, updated_at = now()
		 where id = $1 and status = 'running'
	`, id)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return nil
}

func (s *Store) FailMediaResolution(ctx context.Context, job MediaResolutionJob, resolutionErr error) error {
	message := "image metadata resolution failed"
	if resolutionErr != nil {
		message = resolutionErr.Error()
	}
	retryDelay := mediaResolutionRetryDelay(job.AttemptCount)
	command, err := s.pool.Exec(ctx, `
		update media_resolution_jobs
		   set status = case when attempt_count >= max_attempts then 'failed' else 'pending' end,
		       next_attempt_at = case
		         when attempt_count >= max_attempts then next_attempt_at
		         else now() + ($3 * interval '1 millisecond')
		       end,
		       last_error = $2, locked_at = null, updated_at = now()
		 where id = $1 and status = 'running'
	`, job.ID, message, retryDelay.Milliseconds())
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	s.notifyRealtimeBestEffort(ctx, RealtimeEvent{Type: "message_updated", MessageID: job.MessageID})
	return nil
}

// RetryForbiddenMediaResolution schedules one of the three short retries after
// the first forbidden response, independently of the normal retry budget.
func (s *Store) RetryForbiddenMediaResolution(ctx context.Context, job MediaResolutionJob, forbiddenAttempts int, resolutionErr error) error {
	message := forbiddenMediaErrorMessage(resolutionErr)
	delay := mediaResolutionRetryDelay(forbiddenAttempts)
	command, err := s.pool.Exec(ctx, `
		update media_resolution_jobs
		   set status = 'pending', attempt_count = $4,
		       next_attempt_at = now() + ($3 * interval '1 millisecond'),
		       last_error = $2, locked_at = null, updated_at = now()
		 where id = $1 and status = 'running'
	`, job.ID, message, delay.Milliseconds(), forbiddenAttempts)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	s.notifyRealtimeBestEffort(ctx, RealtimeEvent{Type: "message_updated", MessageID: job.MessageID})
	return nil
}

// DeferForbiddenMediaResolution keeps a fourth forbidden response retryable
// after the monitor has been restarted. It does not affect message capture.
func (s *Store) DeferForbiddenMediaResolution(ctx context.Context, job MediaResolutionJob, resolutionErr error) error {
	message := forbiddenMediaErrorMessage(resolutionErr)
	command, err := s.pool.Exec(ctx, `
		update media_resolution_jobs
		   set status = 'pending', attempt_count = 0,
		       next_attempt_at = now() + interval '5 minutes',
		       last_error = $2, locked_at = null, updated_at = now()
		 where id = $1 and status = 'running'
	`, job.ID, message)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	s.notifyRealtimeBestEffort(ctx, RealtimeEvent{Type: "message_updated", MessageID: job.MessageID})
	return nil
}

func forbiddenMediaErrorMessage(resolutionErr error) string {
	if resolutionErr == nil {
		return "weibo image metadata returned HTTP 403"
	}
	message := resolutionErr.Error()
	if !strings.Contains(message, "HTTP 403") {
		return "HTTP 403: " + message
	}
	return message
}

// RequeueForbiddenMediaResolutions repairs terminal 403 jobs after a login
// recovery, so existing image messages do not require manual clicks.
func (s *Store) RequeueForbiddenMediaResolutions(ctx context.Context) (int64, error) {
	command, err := s.pool.Exec(ctx, `
		with latest as (
		  select distinct on (attachment_id, fid) id, attachment_id, fid
		    from media_resolution_jobs
		   order by attachment_id, fid, created_at desc, id desc
		)
		update media_resolution_jobs job
		   set status = 'pending', attempt_count = 0, next_attempt_at = now(),
		       locked_at = null, updated_at = now()
		  from latest, weibo_message_attachments attachment
		 where job.id = latest.id
		   and attachment.id = latest.attachment_id
		   and coalesce(attachment.url, '') = ''
		   and job.status = 'failed'
		   and job.last_error like '%weibo image metadata returned HTTP 403%'
		   and not exists (
		     select 1 from media_resolution_jobs active
		      where active.attachment_id = job.attachment_id
		        and active.fid = job.fid
		        and active.status in ('pending', 'running')
		   )
	`)
	if err != nil {
		return 0, err
	}
	return command.RowsAffected(), nil
}

func mediaResolutionRetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := time.Second << min(attempt-1, 9)
	return min(delay, 5*time.Minute)
}

func scanMediaResolutionJob(row rowScanner) (MediaResolutionJob, error) {
	var job MediaResolutionJob
	err := row.Scan(&job.ID, &job.MessageID, &job.AttachmentID, &job.FID, &job.Status,
		&job.AttemptCount, &job.MaxAttempts, &job.NextAttemptAt, &job.LastError)
	return job, err
}

func IsNoMediaResolutionJob(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}
