package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestIssueAndParse(t *testing.T) {
	iss := NewIssuer([]byte("test-secret-0123456789"), time.Minute, time.Hour)
	id := uuid.New()
	tok, err := iss.Issue(id, "student")
	if err != nil {
		t.Fatal(err)
	}
	gotID, role, err := iss.Parse(tok.AccessToken, TypeAccess)
	if err != nil || gotID != id || role != "student" {
		t.Fatalf("Parse access = %v %q %v", gotID, role, err)
	}
	if _, _, err := iss.Parse(tok.RefreshToken, TypeAccess); err == nil {
		t.Fatal("a refresh token must not be accepted as an access token")
	}
	if _, _, err := iss.Parse(tok.AccessToken, TypeRefresh); err == nil {
		t.Fatal("an access token must not be accepted as a refresh token")
	}
	other := NewIssuer([]byte("other-secret-0123456789"), time.Minute, time.Hour)
	if _, _, err := other.Parse(tok.AccessToken, TypeAccess); err == nil {
		t.Fatal("a token signed with another secret must be rejected")
	}
}

func TestExpiredTokenRejected(t *testing.T) {
	iss := NewIssuer([]byte("test-secret-0123456789"), -time.Minute, time.Hour)
	tok, _ := iss.Issue(uuid.New(), "vendor")
	if _, _, err := iss.Parse(tok.AccessToken, TypeAccess); err == nil {
		t.Fatal("expired token must be rejected")
	}
}

func TestPasswordHash(t *testing.T) {
	h, err := HashPassword("hunter2-hunter2")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(h, "hunter2-hunter2") || CheckPassword(h, "wrong") {
		t.Fatal("password check failed")
	}
}
