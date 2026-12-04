package store

import (
	"context"
	"encoding/json"
	"time"
)

type DailyDigest struct {
	Date         string          `json:"date"`
	Summary      json.RawMessage `json:"summary,omitempty"`
	View         json.RawMessage `json:"view,omitempty"`
	TextMessages []string        `json:"textMessages,omitempty"`
	SentAt       *time.Time      `json:"sentAt,omitempty"`
	SendCount    int             `json:"sendCount"`
}

type SaveDailyDigestParams struct {
	Date         string
	Summary      json.RawMessage
	View         json.RawMessage
	TextMessages []string
}

func (s *Store) ListDailyDigestDates(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `select to_char(report_date,'YYYY-MM-DD') from daily_digests
		where view_data is not null order by report_date desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	dates := []string{}
	for rows.Next() {
		var date string
		if err := rows.Scan(&date); err != nil {
			return nil, err
		}
		dates = append(dates, date)
	}
	return dates, rows.Err()
}

func (s *Store) GetDailyDigest(ctx context.Context, date string) (DailyDigest, error) {
	var digest DailyDigest
	var textJSON []byte
	err := s.pool.QueryRow(ctx, `select to_char(report_date,'YYYY-MM-DD'),summary_data,view_data,text_messages,
		sent_at,send_count from daily_digests where report_date=$1::date`, date).Scan(
		&digest.Date, &digest.Summary, &digest.View, &textJSON, &digest.SentAt, &digest.SendCount)
	if err != nil {
		return DailyDigest{}, err
	}
	if len(textJSON) > 0 {
		if err := json.Unmarshal(textJSON, &digest.TextMessages); err != nil {
			return DailyDigest{}, err
		}
	}
	return digest, nil
}

func (s *Store) SaveDailyDigest(ctx context.Context, params SaveDailyDigestParams) error {
	var textJSON []byte
	if params.TextMessages != nil {
		var err error
		textJSON, err = json.Marshal(params.TextMessages)
		if err != nil {
			return err
		}
	}
	_, err := s.pool.Exec(ctx, `insert into daily_digests (report_date,summary_data,view_data,text_messages)
		values ($1::date,$2,$3,$4)
		on conflict (report_date) do update set
		  summary_data=coalesce(excluded.summary_data,daily_digests.summary_data),
		  view_data=coalesce(excluded.view_data,daily_digests.view_data),
		  text_messages=coalesce(excluded.text_messages,daily_digests.text_messages),
		  updated_at=now()`, params.Date, params.Summary, params.View, textJSON)
	return err
}

func (s *Store) MarkDailyDigestSent(ctx context.Context, date string) error {
	_, err := s.pool.Exec(ctx, `update daily_digests set sent_at=now(),send_count=send_count+1,updated_at=now()
		where report_date=$1::date`, date)
	return err
}
