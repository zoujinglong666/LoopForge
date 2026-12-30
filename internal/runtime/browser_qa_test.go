package runtime

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

func browserQATestServer(t *testing.T, broken bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/style.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		fmt.Fprint(w, "body{font-family:sans-serif;margin:24px} .card{padding:16px;border:1px solid #ddd}")
	})
	mux.HandleFunc("/app.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		if broken {
			fmt.Fprint(w, "console.error('boom from preview');")
			return
		}
		fmt.Fprint(w, "window.__qaLoaded = true;")
	})
	mux.HandleFunc("/missing.js", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		extra := ""
		if broken {
			extra = `<script src="/missing.js"></script>`
		}
		fmt.Fprintf(w, `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>QA Fixture</title><link rel="stylesheet" href="/style.css"></head><body><div id="root"><div class="card"><h1>QA Fixture</h1><p>Visible content for automatic browser checks.</p><a href="/about">About</a></div></div><script src="/app.js"></script>%s</body></html>`, extra)
	})
	mux.HandleFunc("/about", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>About</title></head><body><div id="root"><main><h1>About page</h1><p>Route content is visible.</p></main></div></body></html>`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestRunBrowserQAPassesCleanPreview(t *testing.T) {
	if _, err := FindChromium(); err != nil {
		t.Skip(err.Error())
	}
	srv := browserQATestServer(t, false)
	res, err := RunBrowserQA(context.Background(), BrowserQAOptions{URL: srv.URL + "/", Timeout: 60 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if res.Report.Status != domain.BrowserQAPassed {
		t.Fatalf("status=%s checks=%+v err=%s", res.Report.Status, res.Report.Checks, res.Report.ErrorText)
	}
	if len(res.Report.Checks) < 6 || len(res.Report.Screenshots) < 3 || len(res.Report.Steps) == 0 {
		t.Fatalf("report incomplete: checks=%d shots=%d steps=%d", len(res.Report.Checks), len(res.Report.Screenshots), len(res.Report.Steps))
	}
	if len(res.Screenshots) < 3 {
		t.Fatalf("screenshots not returned: %d", len(res.Screenshots))
	}
	var routes, viewports, visual bool
	for _, c := range res.Report.Checks {
		if c.ID == "routes" && c.Status == domain.BrowserQACheckPassed {
			routes = true
		}
		if c.ID == "viewport-mobile" && c.Status == domain.BrowserQACheckPassed {
			viewports = true
		}
		if c.ID == "visual" && c.Status == domain.BrowserQACheckPassed {
			visual = true
		}
	}
	if !routes || !viewports || !visual {
		t.Fatalf("expected route/viewport/visual checks passed: %+v", res.Report.Checks)
	}
}

func TestRunBrowserQAFailsOnConsoleAndBrokenResource(t *testing.T) {
	if _, err := FindChromium(); err != nil {
		t.Skip(err.Error())
	}
	srv := browserQATestServer(t, true)
	res, err := RunBrowserQA(context.Background(), BrowserQAOptions{URL: srv.URL + "/", Timeout: 60 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if res.Report.Status != domain.BrowserQAFailed {
		t.Fatalf("expected failed, got %s checks=%+v", res.Report.Status, res.Report.Checks)
	}
	joined := ""
	for _, c := range res.Report.Checks {
		joined += c.ID + ":" + c.Status + ":" + c.Detail + "\n"
	}
	if !strings.Contains(joined, "resources:failed") || !strings.Contains(joined, "console:failed") {
		t.Fatalf("resource/console failures not reported:\n%s", joined)
	}
}
