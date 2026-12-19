package store

import (
	"strings"
	"time"
)

type CommunalSettings struct {
	Enabled   bool
	PublicURL string
	SMTPHost  string
	SMTPPort  int
	SMTPUser  string
	SMTPPass  string
	SMTPFrom  string
}

type CommunalUser struct {
	ID        int64
	Email     string
	Verified  bool
	Blocked   bool
	KeyID     int64
	KeyPrefix string
	CreatedAt string
	ClaimedAt string
	Requests  int64
	Tokens    int64
	Errors    int64
}

func (s *Store) CommunalSettings() (CommunalSettings, error) {
	var c CommunalSettings
	var en int
	err := s.DB.QueryRow(`SELECT enabled, public_url, smtp_host, smtp_port, smtp_user, smtp_pass, smtp_from FROM communal_settings WHERE id=1`).
		Scan(&en, &c.PublicURL, &c.SMTPHost, &c.SMTPPort, &c.SMTPUser, &c.SMTPPass, &c.SMTPFrom)
	c.Enabled = en == 1
	if c.SMTPPort == 0 {
		c.SMTPPort = 587
	}
	return c, err
}

func (s *Store) SaveCommunalSettings(c CommunalSettings) error {
	en := 0
	if c.Enabled {
		en = 1
	}
	if c.SMTPPort == 0 {
		c.SMTPPort = 587
	}
	_, err := s.DB.Exec(`UPDATE communal_settings SET enabled=?, public_url=?, smtp_host=?, smtp_port=?, smtp_user=?, smtp_pass=?, smtp_from=? WHERE id=1`,
		en, strings.TrimSpace(c.PublicURL), strings.TrimSpace(c.SMTPHost), c.SMTPPort, c.SMTPUser, c.SMTPPass, strings.TrimSpace(c.SMTPFrom))
	return err
}

func (s *Store) CommunalUserByEmail(email string) (CommunalUser, error) {
	var u CommunalUser
	var ver, blocked int
	err := s.DB.QueryRow(`SELECT id, email, verified, blocked, key_id, key_prefix, created_at, claimed_at FROM communal_users WHERE email=?`, email).
		Scan(&u.ID, &u.Email, &ver, &blocked, &u.KeyID, &u.KeyPrefix, &u.CreatedAt, &u.ClaimedAt)
	u.Verified = ver == 1
	u.Blocked = blocked == 1
	return u, err
}

func (s *Store) UpsertCommunalPending(email, token, codeHash string, expires time.Time) error {
	now := time.Now().UTC().Format(time.RFC3339)
	exp := expires.UTC().Format(time.RFC3339)
	res, err := s.DB.Exec(`UPDATE communal_users SET confirm_token=?, code_hash=?, code_expires=? WHERE email=?`, token, codeHash, exp, email)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		return nil
	}
	_, err = s.DB.Exec(`INSERT INTO communal_users (email, confirm_token, code_hash, code_expires, created_at) VALUES (?,?,?,?,?)`,
		email, token, codeHash, exp, now)
	return err
}

func (s *Store) ConfirmCommunalEmail(token string) (string, error) {
	var email string
	err := s.DB.QueryRow(`SELECT email FROM communal_users WHERE confirm_token=? AND confirm_token!=''`, token).Scan(&email)
	if err != nil {
		return "", err
	}
	_, err = s.DB.Exec(`UPDATE communal_users SET verified=1, confirm_token='' WHERE email=?`, email)
	return email, err
}

func (s *Store) CommunalCode(email string) (hash, expires string, verified, blocked bool, err error) {
	var ver, bl int
	err = s.DB.QueryRow(`SELECT code_hash, code_expires, verified, blocked FROM communal_users WHERE email=?`, email).
		Scan(&hash, &expires, &ver, &bl)
	return hash, expires, ver == 1, bl == 1, err
}

func (s *Store) SetCommunalKey(email string, keyID int64, prefix string) error {
	_, err := s.DB.Exec(`UPDATE communal_users SET key_id=?, key_prefix=?, claimed_at=?, code_hash='', code_expires='' WHERE email=?`,
		keyID, prefix, time.Now().UTC().Format(time.RFC3339), email)
	return err
}

func (s *Store) CommunalUsers() ([]CommunalUser, error) {
	// One statement. A second query while this cursor is open waits forever:
	// the store keeps a single sqlite connection.
	rows, err := s.DB.Query(`
SELECT u.id, u.email, u.verified, u.blocked, u.key_id, u.key_prefix, u.created_at, u.claimed_at,
       CASE WHEN u.key_prefix = '' THEN 0 ELSE COALESCE(s.requests, 0) END,
       CASE WHEN u.key_prefix = '' THEN 0 ELSE COALESCE(s.tokens, 0) END,
       CASE WHEN u.key_prefix = '' THEN 0 ELSE COALESCE(s.errors, 0) END
FROM communal_users u
LEFT JOIN (
  SELECT key_prefix,
         COUNT(*) AS requests,
         COALESCE(SUM(prompt_tokens + completion_tokens), 0) AS tokens,
         COALESCE(SUM(CASE WHEN status >= 400 THEN 1 ELSE 0 END), 0) AS errors
  FROM request_log
  WHERE key_prefix != ''
  GROUP BY key_prefix
) s ON s.key_prefix = u.key_prefix
ORDER BY u.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CommunalUser
	for rows.Next() {
		var u CommunalUser
		var ver, blocked int
		if err := rows.Scan(
			&u.ID, &u.Email, &ver, &blocked, &u.KeyID, &u.KeyPrefix, &u.CreatedAt, &u.ClaimedAt,
			&u.Requests, &u.Tokens, &u.Errors,
		); err != nil {
			return nil, err
		}
		u.Verified = ver == 1
		u.Blocked = blocked == 1
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) SetCommunalBlocked(id int64, blocked bool) error {
	bl := 0
	if blocked {
		bl = 1
	}
	var keyID int64
	_ = s.DB.QueryRow(`SELECT key_id FROM communal_users WHERE id=?`, id).Scan(&keyID)
	if _, err := s.DB.Exec(`UPDATE communal_users SET blocked=? WHERE id=?`, bl, id); err != nil {
		return err
	}
	if keyID > 0 {
		en := 1
		if blocked {
			en = 0
		}
		_, err := s.DB.Exec(`UPDATE api_keys SET enabled=? WHERE id=?`, en, keyID)
		return err
	}
	return nil
}

func (s *Store) DeleteCommunalUser(id int64) error {
	var keyID int64
	_ = s.DB.QueryRow(`SELECT key_id FROM communal_users WHERE id=?`, id).Scan(&keyID)
	if keyID > 0 {
		_ = s.DeleteKey(keyID)
	}
	_, err := s.DB.Exec(`DELETE FROM communal_users WHERE id=?`, id)
	return err
}

func (s *Store) SharedModelAliases() ([]string, error) {
	rows, err := s.DB.Query(`SELECT alias FROM models WHERE enabled=1 AND hub_share=1 ORDER BY alias`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var alias string
		if err := rows.Scan(&alias); err != nil {
			return nil, err
		}
		if alias != "" {
			names = append(names, alias)
		}
	}
	return names, rows.Err()
}
