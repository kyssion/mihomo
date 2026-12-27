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

func TestTextRedactsQuotedAndJSONSecrets(t *testing.T) {
	input := `secret="quoted secret" password: 'single secret' {"token":"json-token","api_key":"json-key"} Authorization: Basic dXNlcjpwYXNz`
	got := Text(input)
	for _, secret := range []string{"quoted secret", "single secret", "json-token", "json-key", "dXNlcjpwYXNz"} {
		if strings.Contains(got, secret) {
			t.Fatalf("text still contains %q: %s", secret, got)
		}
	}
}

func TestURLFallbackMasksMalformedURLUserinfo(t *testing.T) {
	got := URL("https://alice:pass@example.com/%zz?token=abc#frag")
	if strings.Contains(got, "alice") || strings.Contains(got, "pass") || strings.Contains(got, "abc") || strings.Contains(got, "frag") {
		t.Fatalf("malformed url not redacted: %s", got)
	}
}

func TestTextRedactsUppercaseAndProxySchemeURLs(t *testing.T) {
	input := `HTTPS://alice:secret@example.com/sub?api_key=topsecret VLESS://bob:pass@example.net:443?security=reality&pbk=pubkey#frag https://example.com/api/v1/0123456789abcdef0123456789abcdef/sub`
	got := Text(input)
	for _, secret := range []string{"alice", "secret@", "topsecret", "bob", "pass@", "pubkey", "0123456789abcdef0123456789abcdef"} {
		if strings.Contains(got, secret) {
			t.Fatalf("text still contains %q: %s", secret, got)
		}
	}
}
