package route

import (
	"regexp"
	"strings"
	"testing"

	"github.com/metacubex/http"
	"github.com/metacubex/http/httptest"
)

func TestEmbeddedWebUI(t *testing.T) {
	previous := uiPath
	uiPath = ""
	defer func() { uiPath = previous }()

	handler := router(false, "", "", Cors{})

	t.Run("index is served at /ui/", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ui/", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d (%s)", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if !strings.Contains(body, `<div id="root">`) {
			t.Fatalf("expected embedded index.html, got %q", body)
		}
		if !strings.Contains(body, "mihomo 控制台") {
			t.Fatalf("expected page title in embedded index.html")
		}

		matches := regexp.MustCompile(`/ui/(assets/[^"]+\.js)`).FindStringSubmatch(body)
		if len(matches) != 2 {
			t.Fatalf("expected hashed script asset in index.html, got %q", body)
		}

		assetReq := httptest.NewRequest(http.MethodGet, "/ui/"+matches[1], nil)
		assetRec := httptest.NewRecorder()
		handler.ServeHTTP(assetRec, assetReq)
		if assetRec.Code != http.StatusOK || assetRec.Body.Len() == 0 {
			t.Fatalf("expected embedded asset to be served, got status %d len %d", assetRec.Code, assetRec.Body.Len())
		}
	})

	t.Run("/ui redirects to /ui/", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ui", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusTemporaryRedirect {
			t.Fatalf("expected status 307, got %d", rec.Code)
		}
		if location := rec.Header().Get("Location"); location != "/ui/" {
			t.Fatalf("expected redirect to /ui/, got %q", location)
		}
	})

	t.Run("core upgrade route is removed", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/upgrade", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected core upgrade route to be absent, got status %d", rec.Code)
		}
	})

	t.Run("external UI can be cleared back to embedded UI", func(t *testing.T) {
		SetUIPath("some-ui")
		if uiPath == "" {
			t.Fatal("expected uiPath to be set")
		}
		SetUIPath("")
		if uiPath != "" {
			t.Fatalf("expected uiPath to be cleared, got %q", uiPath)
		}
	})
}
