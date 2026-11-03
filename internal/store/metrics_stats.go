package store

import (
	"strings"
	"time"
	"unicode/utf8"
)

// MetricsSum is one billing window (current UTC hour, UTC day, or all time).
type MetricsSum struct {
	N, Prompt, Completion, Cached, CacheWrite, Bytes, Errors int64
	Cost, Saved                                              float64
}

// MetricsUsage is the lifetime rollup of one model, backend and key prefix.
type MetricsUsage struct {
	Model, Backend, Key                                      string
	N, Prompt, Completion, Cached, CacheWrite, Bytes, Errors int64
	Cost, Saved, PromptUSD, Discount                         float64
}

// QueueLoad is jobs currently stored for one queue and status.
type QueueLoad struct {
	Queue, Status string
	N, Bytes      int64
	Oldest        time.Duration
}

// LabelCount is a small grouped count for gauges.
type LabelCount struct {
	A, B string
	N    int64
}

func metricLabel(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == '"' || r == '\\' {
			return -1
		}
		return r
	}, s)
	if s == "" {
		return "-"
	}
	if utf8.RuneCountInString(s) > 120 {
		i := 0
		for n := 0; n < 120; n++ {
			_, w := utf8.DecodeRuneInString(s[i:])
			i += w
		}
		s = s[:i]
	}
	return s
}

func (s *Store) addModelUsage(model, backend, key string, prompt, completion, cached, cacheWrite int, bytesOut int64, cost, saved, promptUSD, discount float64, errors int) {
	if cost < 0 {
		cost = 0
	}
	if saved < 0 {
		saved = 0
	}
	if promptUSD < 0 {
		promptUSD = 0
	}
	if discount < 0 {
		discount = 0
	}
	if bytesOut < 0 {
		bytesOut = 0
	}
	_, _ = s.DB.Exec(`
INSERT INTO billing_model (
  model, backend, key_prefix, n, prompt_tokens, completion_tokens, cached_tokens, cache_write_tokens,
  bytes_out, usage_cost, saved_usd, prompt_usd, cache_discount, errors)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(model, backend, key_prefix) DO UPDATE SET
  n=n+excluded.n,
  prompt_tokens=prompt_tokens+excluded.prompt_tokens,
  completion_tokens=completion_tokens+excluded.completion_tokens,
  cached_tokens=cached_tokens+excluded.cached_tokens,
  cache_write_tokens=cache_write_tokens+excluded.cache_write_tokens,
  bytes_out=bytes_out+excluded.bytes_out,
  usage_cost=usage_cost+excluded.usage_cost,
  saved_usd=saved_usd+excluded.saved_usd,
  prompt_usd=prompt_usd+excluded.prompt_usd,
  cache_discount=cache_discount+excluded.cache_discount,
  errors=errors+excluded.errors`,
		metricLabel(model), metricLabel(backend), metricLabel(key),
		1, prompt, completion, cached, cacheWrite, bytesOut, cost, saved, promptUSD, discount, errors)
}

func (s *Store) BillingSince(from, to time.Time) (MetricsSum, error) {
	q := `SELECT COALESCE(SUM(n),0), COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0),
COALESCE(SUM(cached_tokens),0), COALESCE(SUM(cache_write_tokens),0), COALESCE(SUM(bytes_out),0),
COALESCE(SUM(errors),0), COALESCE(SUM(usage_cost),0), COALESCE(SUM(saved_usd),0) FROM billing_hour`
	var args []any
	if !from.IsZero() || !to.IsZero() {
		q += ` WHERE 1=1`
		if !from.IsZero() {
			q += ` AND hour>=?`
			args = append(args, hourKey(from))
		}
		if !to.IsZero() {
			q += ` AND hour<?`
			args = append(args, hourKey(to))
		}
	}
	var out MetricsSum
	err := s.DB.QueryRow(q, args...).Scan(&out.N, &out.Prompt, &out.Completion, &out.Cached, &out.CacheWrite, &out.Bytes, &out.Errors, &out.Cost, &out.Saved)
	return out, err
}

func (s *Store) UsageByModel() ([]MetricsUsage, error) {
	rows, err := s.DB.Query(`
SELECT model, backend, key_prefix, n, prompt_tokens, completion_tokens, cached_tokens, cache_write_tokens,
  bytes_out, usage_cost, saved_usd, prompt_usd, cache_discount, errors
FROM billing_model ORDER BY n DESC LIMIT 2000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MetricsUsage
	for rows.Next() {
		var u MetricsUsage
		if err := rows.Scan(&u.Model, &u.Backend, &u.Key, &u.N, &u.Prompt, &u.Completion, &u.Cached, &u.CacheWrite, &u.Bytes, &u.Cost, &u.Saved, &u.PromptUSD, &u.Discount, &u.Errors); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) QueueLoad() ([]QueueLoad, error) {
	rows, err := s.DB.Query(`
SELECT q.name, j.status, COUNT(*), COALESCE(SUM(j.bytes),0), COALESCE(MIN(j.created_at),'')
FROM queue_jobs j JOIN queues q ON q.id=j.queue_id
GROUP BY q.name, j.status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now().UTC()
	var out []QueueLoad
	for rows.Next() {
		var row QueueLoad
		var oldest string
		if err := rows.Scan(&row.Queue, &row.Status, &row.N, &row.Bytes, &oldest); err != nil {
			return nil, err
		}
		if t, err := time.Parse(time.RFC3339Nano, oldest); err == nil {
			row.Oldest = now.Sub(t)
			if row.Oldest < 0 {
				row.Oldest = 0
			}
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (s *Store) SQLiteBytes() int64 {
	var n int64
	err := s.DB.QueryRow(`SELECT (SELECT * FROM pragma_page_count()) * (SELECT * FROM pragma_page_size())`).Scan(&n)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (s *Store) CountByEnabled(table string) (enabled, disabled int64) {
	switch table {
	case "security_policies", "mcp_upstreams", "a2a_upstreams":
	default:
		return 0, 0
	}
	rows, err := s.DB.Query(`SELECT enabled, COUNT(*) FROM ` + table + ` GROUP BY enabled`)
	if err != nil {
		return 0, 0
	}
	defer rows.Close()
	for rows.Next() {
		var en, n int64
		if err := rows.Scan(&en, &n); err != nil {
			return enabled, disabled
		}
		if en == 1 {
			enabled = n
		} else {
			disabled = n
		}
	}
	return enabled, disabled
}

func (s *Store) CountGrouped(query string) []LabelCount {
	rows, err := s.DB.Query(query)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []LabelCount
	for rows.Next() {
		var row LabelCount
		if err := rows.Scan(&row.A, &row.B, &row.N); err != nil {
			return out
		}
		out = append(out, row)
	}
	return out
}

func (s *Store) CountOne(query string) int64 {
	var n int64
	if err := s.DB.QueryRow(query).Scan(&n); err != nil {
		return 0
	}
	return n
}
