package redact

import (
	"strings"
	"testing"
)

func TestURLMasksCredentialsAndQuery(t *testing.T) {
	got := URL("https://user:pass@example.com/sub/path?token=super-secret&flag=1#frag")
	if strings.Contains(got, "user") || strings.Contains(got, "pass") ||
		strings.Contains(got, "super-secret") || strings.Contains(got, "frag") {
		t.Fatalf("url not redacted: %s", got)
	}
	if !strings.Contains(got, "example.com/sub/path") || !strings.Contains(got, "token=***") {
		t.Fatalf("unexpected redacted url: %s", got)
	}
}

func TestTextRedactsSecrets(t *testing.T) {
	input := `fetch https://alice:secret@example.com/api?token=abc123 failed: Authorization: Bearer eyJhbGciOi.secret.sig secret=mysecret`
	got := Text(input)
	for _, secret := range []string{"alice", "secret@", "abc123", "eyJhbGciOi", "mysecret"} {
		if strings.Contains(got, secret) {
			t.Fatalf("text still contains %q: %s", secret, got)
		}
	}
	if !strings.Contains(got, "Bearer ***") {
		t.Fatalf("expected bearer token mask, got: %s", got)
	}
	plain := "configuration applied successfully"
	if Text(plain) != plain {
		t.Fatalf("plain text changed: %s", Text(plain))
	}
}
