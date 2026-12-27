package route

import "testing"

func TestSplitStructuredLog(t *testing.T) {
	message, fields := splitStructuredLog("[ConfigSource] refreshed sub")
	if message != "refreshed sub" || len(fields) != 1 || fields[0].Key != "module" || fields[0].Value != "ConfigSource" {
		t.Fatalf("unexpected structured split: message=%q fields=%+v", message, fields)
	}
	plain, fields := splitStructuredLog("Initial configuration complete")
	if plain != "Initial configuration complete" || len(fields) != 0 {
		t.Fatalf("plain log should not be split: message=%q fields=%+v", plain, fields)
	}
	onlyTag, fields := splitStructuredLog("[Proxy]")
	if onlyTag != "[Proxy]" || len(fields) != 0 {
		t.Fatalf("tag-only log should be kept intact: message=%q fields=%+v", onlyTag, fields)
	}
}
