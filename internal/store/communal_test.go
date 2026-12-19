package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/javded-itres/mikrollm/internal/domain"
)

func TestCommunalUsersCountsWithoutHoldingTheConnection(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := st.DB.Exec(
		`INSERT INTO communal_users (email, verified, key_prefix, created_at) VALUES (?,?,?,?)`,
		"person@example.com", 1, "abc123", now,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(
		`INSERT INTO communal_users (email, verified, created_at) VALUES (?,?,?)`,
		"waiting@example.com", 0, now,
	); err != nil {
		t.Fatal(err)
	}
	st.Log("abc123", "m", "b", 200, time.Millisecond, 8, domain.TokenUsage{PromptTokens: 3, CompletionTokens: 4})
	st.Log("abc123", "m", "b", 500, time.Millisecond, 8, domain.TokenUsage{PromptTokens: 1, CompletionTokens: 1})

	done := make(chan []CommunalUser, 1)
	failed := make(chan error, 1)
	go func() {
		users, err := st.CommunalUsers()
		if err != nil {
			failed <- err
			return
		}
		done <- users
	}()
	select {
	case err := <-failed:
		t.Fatal(err)
	case users := <-done:
		if len(users) != 2 {
			t.Fatalf("users %d", len(users))
		}
		if users[0].Email != "waiting@example.com" || users[0].Requests != 0 || users[0].Verified {
			t.Fatalf("waiting user %+v", users[0])
		}
		got := users[1]
		if got.Email != "person@example.com" || !got.Verified || got.Requests != 2 || got.Tokens != 9 || got.Errors != 1 {
			t.Fatalf("claimed user %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("communal user list blocked the only sqlite connection")
	}
}
