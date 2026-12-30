package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"agentflow/internal/domain"
)

type BrowserQABaseline struct {
	Bytes []byte
	Key   string
}

type BrowserQAOptions struct {
	URL             string
	Baseline        map[string]BrowserQABaseline
	Timeout         time.Duration
	VisualThreshold float64 // percent of changed pixels; default 5
}

type BrowserQAResult struct {
	Report      domain.BrowserQAReport
	Screenshots map[string][]byte
}

type qaViewportSpec struct {
	Name   string
	Label  string
	Width  int
	Height int
	Mobile bool
}

var browserQADefaultViewports = []qaViewportSpec{
	{Name: "desktop", Label: "桌面 1440×900", Width: 1440, Height: 900},
	{Name: "tablet", Label: "平板 768×1024", Width: 768, Height: 1024},
	{Name: "mobile", Label: "手机 390×844", Width: 390, Height: 844, Mobile: true},
}

const browserQAPageProbeScript = `(() => {
  const root = document.getElementById('root') || document.getElementById('app') || document.body;
  const text = String(document.body ? document.body.innerText : '').trim();
  const anchors = [];
  for (const a of document.querySelectorAll('a[href]')) {
    const href = a.href || '';
    if (href && !anchors.includes(href)) anchors.push(href);
  }
  const brokenImages = [];
  for (const img of document.images) {
    if (!img.complete || img.naturalWidth === 0) brokenImages.push(img.currentSrc || img.src || 'image');
  }
  const doc = document.documentElement;
  const visibleControls = [...document.querySelectorAll('button,a,input,select,textarea')].filter(e => {
    const r = e.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) return false;
    const s = getComputedStyle(e);
    return s.display !== 'none' && s.visibility !== 'hidden';
  }).length;
  return {
    url: location.href,
    title: document.title || '',
    ready: document.readyState || '',
    textLength: text.length,
    rootChildren: root ? root.children.length : 0,
    innerWidth: window.innerWidth || doc.clientWidth || 0,
    innerHeight: window.innerHeight || doc.clientHeight || 0,
    scrollWidth: Math.max(doc.scrollWidth || 0, document.body ? document.body.scrollWidth : 0),
    scrollHeight: Math.max(doc.scrollHeight || 0, document.body ? document.body.scrollHeight : 0),
    overflow: (doc.scrollWidth || 0) > (window.innerWidth || doc.clientWidth || 0) + 1,
    anchors,
    brokenImages,
    visibleControls
  };
})()`

type qaRequest struct {
	id        string
	url       string
	method    string
	kind      string
	status    int
	failed    bool
	errorText string
	finished  bool
}

type qaEventCollector struct {
	mu         sync.Mutex
	session    string
	requests   map[string]*qaRequest
	order      []string
	console    []string
	exceptions []string
	logErrors  []string
}

func (c *qaEventCollector) setSession(session string) {
	c.mu.Lock()
	c.session = session
	c.mu.Unlock()
}

func (c *qaEventCollector) onEvent(msg cdpMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session == "" || msg.SessionID != c.session {
		return
	}
	switch msg.Method {
	case "Network.requestWillBeSent":
		var ev struct {
			RequestID string `json:"requestId"`
			Request   struct {
				URL    string `json:"url"`
				Method string `json:"method"`
			} `json:"request"`
			Type string `json:"type"`
		}
		if json.Unmarshal(msg.Params, &ev) != nil || ev.RequestID == "" {
			return
		}
		req := c.requests[ev.RequestID]
		if req == nil {
			req = &qaRequest{id: ev.RequestID}
			c.requests[ev.RequestID] = req
			c.order = append(c.order, ev.RequestID)
		}
		req.url = ev.Request.URL
		req.method = ev.Request.Method
		if ev.Type != "" {
			req.kind = ev.Type
		}
	case "Network.responseReceived":
		var ev struct {
			RequestID string `json:"requestId"`
			Response  struct {
				URL    string `json:"url"`
				Status int    `json:"status"`
			} `json:"response"`
			Type string `json:"type"`
		}
		if json.Unmarshal(msg.Params, &ev) != nil {
			return
		}
		req := c.requests[ev.RequestID]
		if req == nil {
			req = &qaRequest{id: ev.RequestID}
			c.requests[ev.RequestID] = req
			c.order = append(c.order, ev.RequestID)
		}
		if ev.Response.URL != "" {
			req.url = ev.Response.URL
		}
		req.status = ev.Response.Status
		if ev.Type != "" {
			req.kind = ev.Type
		}
	case "Network.loadingFinished":
		var ev struct {
			RequestID string `json:"requestId"`
		}
		if json.Unmarshal(msg.Params, &ev) == nil {
			if req := c.requests[ev.RequestID]; req != nil {
				req.finished = true
			}
		}
	case "Network.loadingFailed":
		var ev struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			ErrorText string `json:"errorText"`
		}
		if json.Unmarshal(msg.Params, &ev) != nil {
			return
		}
		req := c.requests[ev.RequestID]
		if req == nil {
			req = &qaRequest{id: ev.RequestID}
			c.requests[ev.RequestID] = req
			c.order = append(c.order, ev.RequestID)
		}
		if ev.Type != "" {
			req.kind = ev.Type
		}
		req.failed = true
		req.errorText = ev.ErrorText
		req.finished = true
	case "Runtime.consoleAPICalled":
		var ev struct {
			Type string `json:"type"`
			Args []struct {
				Type        string `json:"type"`
				Value       any    `json:"value"`
				Description string `json:"description"`
			} `json:"args"`
		}
		if json.Unmarshal(msg.Params, &ev) != nil || ev.Type != "error" {
			return
		}
		var parts []string
		for _, arg := range ev.Args {
			text := strings.TrimSpace(arg.Description)
			if text == "" && arg.Value != nil {
				text = strings.TrimSpace(fmt.Sprint(arg.Value))
			}
			if text != "" {
				parts = append(parts, text)
			}
		}
		line := strings.TrimSpace(strings.Join(parts, " "))
		if line != "" {
			c.console = append(c.console, line)
		}
	case "Runtime.exceptionThrown":
		var ev struct {
			ExceptionDetails struct {
				Text      string `json:"text"`
				URL       string `json:"url"`
				Line      int    `json:"lineNumber"`
				Exception struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if json.Unmarshal(msg.Params, &ev) != nil {
			return
		}
		text := strings.TrimSpace(ev.ExceptionDetails.Exception.Description)
		if text == "" {
			text = strings.TrimSpace(ev.ExceptionDetails.Text)
		}
		if text != "" {
			c.exceptions = append(c.exceptions, text)
		}
	case "Log.entryAdded":
		var ev struct {
			Entry struct {
				Level string `json:"level"`
				Text  string `json:"text"`
				URL   string `json:"url"`
			} `json:"entry"`
		}
		if json.Unmarshal(msg.Params, &ev) != nil || ev.Entry.Level != "error" {
			return
		}
		if browserQAIgnoredNoiseURL(ev.Entry.URL) {
			return
		}
		text := strings.TrimSpace(ev.Entry.Text)
		if text != "" {
			c.logErrors = append(c.logErrors, text)
		}
	}
}

// browserQAIgnoredNoiseURL filters requests that browsers issue on their own
// and that do not indicate a preview defect, such as favicon probes.
func browserQAIgnoredNoiseURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	base := strings.ToLower(path.Base(u.Path))
	return strings.HasPrefix(base, "favicon") && strings.HasSuffix(base, ".ico")
}

func (c *qaEventCollector) pendingCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, req := range c.requests {
		if !req.finished && !strings.HasPrefix(req.url, "data:") && !strings.HasPrefix(req.url, "blob:") {
			n++
		}
	}
	return n
}

func (c *qaEventCollector) resourceFailures() (total int, failures []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	seen := map[string]bool{}
	for _, id := range c.order {
		req := c.requests[id]
		if req == nil || req.url == "" || strings.HasPrefix(req.url, "data:") || strings.HasPrefix(req.url, "blob:") {
			continue
		}
		if !strings.HasPrefix(req.url, "http://") && !strings.HasPrefix(req.url, "https://") {
			continue
		}
		kind := strings.ToLower(req.kind)
		if kind == "xhr" || kind == "fetch" || kind == "eventsource" || kind == "websocket" {
			continue
		}
		if req.status == 404 && browserQAIgnoredNoiseURL(req.url) {
			continue
		}
		total++
		if req.failed || req.status >= 400 {
			detail := fmt.Sprintf("%s %s", req.method, req.url)
			if req.failed && req.errorText != "" {
				detail += " (" + req.errorText + ")"
			} else if req.status > 0 {
				detail += fmt.Sprintf(" -> HTTP %d", req.status)
			}
			if !seen[detail] {
				seen[detail] = true
				failures = append(failures, detail)
			}
		}
	}
	return total, failures
}

func (c *qaEventCollector) apiSummary() (total int, failures, warnings []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	seen := map[string]bool{}
	for _, id := range c.order {
		req := c.requests[id]
		if req == nil || req.url == "" {
			continue
		}
		kind := strings.ToLower(req.kind)
		if kind != "xhr" && kind != "fetch" {
			continue
		}
		total++
		detail := fmt.Sprintf("%s %s", req.method, req.url)
		if req.failed {
			if req.errorText != "" {
				detail += " (" + req.errorText + ")"
			}
			if !seen[detail] {
				seen[detail] = true
				failures = append(failures, detail)
			}
			continue
		}
		if req.status >= 500 || (req.status >= 400 && req.status != 401 && req.status != 403) {
			detail += fmt.Sprintf(" -> HTTP %d", req.status)
			if !seen[detail] {
				seen[detail] = true
				failures = append(failures, detail)
			}
		} else if req.status == 401 || req.status == 403 {
			detail += fmt.Sprintf(" -> HTTP %d", req.status)
			if !seen[detail] {
				seen[detail] = true
				warnings = append(warnings, detail)
			}
		}
	}
	return total, failures, warnings
}

func (c *qaEventCollector) consoleMessages() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	add := func(text string) {
		text = strings.TrimSpace(text)
		if text == "" || seen[text] {
			return
		}
		seen[text] = true
		out = append(out, text)
	}
	for _, text := range c.exceptions {
		add(text)
	}
	for _, text := range c.console {
		add(text)
	}
	for _, text := range c.logErrors {
		add(text)
	}
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

func (c *qaEventCollector) reset() {
	c.mu.Lock()
	c.requests = map[string]*qaRequest{}
	c.order = nil
	c.console = nil
	c.exceptions = nil
	c.logErrors = nil
	c.mu.Unlock()
}

type qaPageProbe struct {
	URL             string   `json:"url"`
	Title           string   `json:"title"`
	Ready           string   `json:"ready"`
	TextLength      int      `json:"textLength"`
	RootChildren    int      `json:"rootChildren"`
	InnerWidth      float64  `json:"innerWidth"`
	InnerHeight     float64  `json:"innerHeight"`
	ScrollWidth     float64  `json:"scrollWidth"`
	ScrollHeight    float64  `json:"scrollHeight"`
	Overflow        bool     `json:"overflow"`
	Anchors         []string `json:"anchors"`
	BrokenImages    []string `json:"brokenImages"`
	VisibleControls int      `json:"visibleControls"`
}

func qaEvaluate(ctx context.Context, client *cdpClient, session, expression string, out any) error {
	var result cdpEvaluateResult
	if err := client.call(ctx, session, "Runtime.evaluate", map[string]any{
		"expression": expression, "returnByValue": true, "awaitPromise": true,
	}, &result); err != nil {
		return err
	}
	if result.ExceptionDetails != nil {
		msg := result.ExceptionDetails.Exception.Description
		if msg == "" {
			msg = result.ExceptionDetails.Text
		}
		return fmt.Errorf("page script failed: %s", msg)
	}
	if out == nil || len(result.Result.Value) == 0 {
		return nil
	}
	return json.Unmarshal(result.Result.Value, out)
}

func qaWaitDocument(ctx context.Context, client *cdpClient, session string, events *qaEventCollector) error {
	deadline := time.Now().Add(18 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var ready string
		_ = qaEvaluate(ctx, client, session, "document.readyState", &ready)
		if ready == "complete" && events.pendingCount() == 0 {
			break
		}
		time.Sleep(180 * time.Millisecond)
	}
	contentDeadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(contentDeadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var probe qaPageProbe
		if err := qaEvaluate(ctx, client, session, browserQAPageProbeScript, &probe); err == nil &&
			(probe.TextLength > 0 || probe.RootChildren > 0) {
			break
		}
		time.Sleep(220 * time.Millisecond)
	}
	time.Sleep(800 * time.Millisecond)
	return nil
}

func qaNavigate(ctx context.Context, client *cdpClient, session, targetURL string, events *qaEventCollector) error {
	var nav struct {
		ErrorText string `json:"errorText"`
	}
	if err := client.call(ctx, session, "Page.navigate", map[string]any{"url": targetURL}, &nav); err != nil {
		return err
	}
	if strings.TrimSpace(nav.ErrorText) != "" {
		return errors.New(strings.TrimSpace(nav.ErrorText))
	}
	return qaWaitDocument(ctx, client, session, events)
}

func qaSetViewport(ctx context.Context, client *cdpClient, session string, spec qaViewportSpec) error {
	params := map[string]any{
		"width": spec.Width, "height": spec.Height, "deviceScaleFactor": 1,
		"mobile": spec.Mobile, "screenWidth": spec.Width, "screenHeight": spec.Height,
	}
	if err := client.call(ctx, session, "Emulation.setDeviceMetricsOverride", params, nil); err != nil {
		return err
	}
	_ = client.call(ctx, session, "Emulation.setTouchEmulationEnabled", map[string]any{"enabled": spec.Mobile, "maxTouchPoints": 1}, nil)
	return nil
}

func qaCapture(ctx context.Context, client *cdpClient, session string) ([]byte, error) {
	var shot struct {
		Data string `json:"data"`
	}
	if err := client.call(ctx, session, "Page.captureScreenshot", map[string]any{
		"format": "jpeg", "quality": 82, "fromSurface": true, "captureBeyondViewport": false,
	}, &shot); err != nil {
		return nil, err
	}
	if strings.TrimSpace(shot.Data) == "" {
		return nil, errors.New("empty screenshot")
	}
	return base64.StdEncoding.DecodeString(shot.Data)
}

func qaImageDiffPercent(baselineBytes, currentBytes []byte) (float64, bool) {
	if len(baselineBytes) == 0 {
		return 0, false
	}
	if bytes.Equal(baselineBytes, currentBytes) {
		return 0, true
	}
	base, err := jpeg.Decode(bytes.NewReader(baselineBytes))
	if err != nil {
		return 100, true
	}
	cur, err := jpeg.Decode(bytes.NewReader(currentBytes))
	if err != nil {
		return 100, true
	}
	if base.Bounds().Dx() != cur.Bounds().Dx() || base.Bounds().Dy() != cur.Bounds().Dy() {
		return 100, true
	}
	w, h := base.Bounds().Dx(), base.Bounds().Dy()
	total := w * h
	if total <= 0 {
		return 100, true
	}
	changed := 0
	step := 1
	if total > 2_000_000 {
		step = 2
	}
	for y := 0; y < h; y += step {
		for x := 0; x < w; x += step {
			br, bg, bb, _ := base.At(base.Bounds().Min.X+x, base.Bounds().Min.Y+y).RGBA()
			cr, cg, cb, _ := cur.At(cur.Bounds().Min.X+x, cur.Bounds().Min.Y+y).RGBA()
			dr := math.Abs(float64(br>>8) - float64(cr>>8))
			dg := math.Abs(float64(bg>>8) - float64(cg>>8))
			db := math.Abs(float64(bb>>8) - float64(cb>>8))
			if dr+dg+db > 45 {
				changed++
			}
		}
	}
	sampled := 0
	for y := 0; y < h; y += step {
		sampled += (w + step - 1) / step
	}
	if sampled <= 0 {
		return 100, true
	}
	return float64(changed) * 100 / float64(sampled), true
}

func browserQASha256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func browserQADetailList(items []string, limit int) string {
	if len(items) == 0 {
		return ""
	}
	if limit <= 0 || len(items) <= limit {
		return strings.Join(items, "；")
	}
	return strings.Join(items[:limit], "；") + fmt.Sprintf("；等 %d 项", len(items))
}

func browserQACloseProcess(cmd *exec.Cmd, exited <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	select {
	case <-exited:
	case <-time.After(3 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// RunBrowserQA launches an isolated headless Chromium against a preview URL,
// performs smoke/console/resource/API/route/multi-viewport/screenshot checks and
// returns a replayable report. When no browser binary is available the report is
// marked unavailable instead of failing with a transport error.
func RunBrowserQA(parent context.Context, opts BrowserQAOptions) (BrowserQAResult, error) {
	started := time.Now().UTC()
	report := domain.BrowserQAReport{Status: domain.BrowserQAUnavailable, StartedAt: started, Checks: []domain.BrowserQACheck{}, Screenshots: []domain.BrowserQAScreenshot{}, Steps: []domain.BrowserQAStep{}}
	result := BrowserQAResult{Report: report}
	finish := func() BrowserQAResult {
		result.Report.FinishedAt = time.Now().UTC()
		result.Report.DurationMs = time.Since(started).Milliseconds()
		return result
	}
	targetURL := strings.TrimSpace(opts.URL)
	if targetURL == "" {
		return finish(), errors.New("missing preview URL")
	}
	binary, err := FindChromium()
	if err != nil {
		result.Report.Status = domain.BrowserQAUnavailable
		result.Report.ErrorText = err.Error()
		result.Report.Checks = append(result.Report.Checks, domain.BrowserQACheck{
			ID: "browser", Group: "browser", Name: "自动浏览器可用", Status: domain.BrowserQACheckFailed, Detail: err.Error(),
		})
		result.Report.Steps = append(result.Report.Steps, domain.BrowserQAStep{
			At: time.Now().UTC(), Phase: "browser", Action: "启动自动验收浏览器", Detail: err.Error(), Status: domain.BrowserQACheckFailed,
		})
		return finish(), nil
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	dir, err := os.MkdirTemp("", "loopforge-browser-qa-")
	if err != nil {
		return finish(), err
	}
	defer os.RemoveAll(dir)
	profile := filepath.Join(dir, "profile")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return finish(), err
	}
	args := []string{
		"--headless=new", "--remote-debugging-address=127.0.0.1", "--remote-debugging-port=0",
		"--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check",
		"--disable-gpu", "--disable-software-rasterizer",
		"--disable-background-networking", "--disable-extensions", "--disable-sync",
		"--metrics-recording-only", "--mute-audio", "--hide-scrollbars",
		"--window-size=1440,900", "--force-device-scale-factor=1", "--lang=zh-CN",
	}
	if os.Geteuid() == 0 {
		args = append(args, "--no-sandbox", "--disable-dev-shm-usage")
	}
	cmd := exec.Command(binary, append(args, "about:blank")...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return finish(), fmt.Errorf("start headless browser: %w", err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	defer browserQACloseProcess(cmd, exited)

	port, wsPath, err := waitDevToolsActivePort(ctx, profile, exited)
	if err != nil {
		result.Report.Status = domain.BrowserQAUnavailable
		result.Report.ErrorText = err.Error()
		result.Report.Checks = append(result.Report.Checks, domain.BrowserQACheck{
			ID: "browser", Group: "browser", Name: "自动浏览器可用", Status: domain.BrowserQACheckFailed, Detail: err.Error(),
		})
		return finish(), nil
	}
	transport, err := dialWebSocketCDP(ctx, fmt.Sprintf("ws://127.0.0.1:%d%s", port, wsPath))
	if err != nil {
		return finish(), err
	}
	events := &qaEventCollector{requests: map[string]*qaRequest{}}
	client := newCDPClient(transport, events.onEvent)
	defer client.close()

	var version struct {
		Product string `json:"product"`
	}
	_ = client.call(ctx, "", "Browser.getVersion", nil, &version)
	result.Report.BrowserVersion = strings.TrimSpace(version.Product)

	var created struct {
		TargetID string `json:"targetId"`
	}
	if err := client.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"}, &created); err != nil {
		return finish(), err
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := client.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": created.TargetID, "flatten": true}, &attached); err != nil {
		return finish(), err
	}
	session := attached.SessionID
	events.setSession(session)
	for _, method := range []string{"Page.enable", "Runtime.enable", "Network.enable", "Log.enable"} {
		if err := client.call(ctx, session, method, nil, nil); err != nil {
			return finish(), err
		}
	}

	now := func() time.Time { return time.Now().UTC() }
	addStep := func(phase, action, detail, status, shotKey string, began time.Time) {
		result.Report.Steps = append(result.Report.Steps, domain.BrowserQAStep{
			At: now(), Phase: phase, Action: action, Detail: detail, Status: status,
			ScreenshotKey: shotKey, DurationMs: time.Since(began).Milliseconds(),
		})
	}
	addCheck := func(id, group, name, status, detail string) {
		result.Report.Checks = append(result.Report.Checks, domain.BrowserQACheck{ID: id, Group: group, Name: name, Status: status, Detail: detail})
	}
	storeScreenshot := func(name, label, viewport, route string, data []byte) domain.BrowserQAScreenshot {
		key := browserQASha256(data)
		if result.Screenshots == nil {
			result.Screenshots = map[string][]byte{}
		}
		result.Screenshots[name] = data
		shot := domain.BrowserQAScreenshot{Name: name, Label: label, Viewport: viewport, Route: route, ScreenshotKey: key}
		if baseline, ok := opts.Baseline[name]; ok && len(baseline.Bytes) > 0 {
			shot.BaselineKey = baseline.Key
			diff, _ := qaImageDiffPercent(baseline.Bytes, data)
			shot.DiffPercent = math.Round(diff*100) / 100
			threshold := opts.VisualThreshold
			if threshold <= 0 {
				threshold = 5
			}
			if diff > threshold {
				shot.VisualStatus = domain.BrowserQAFailed
			} else {
				shot.VisualStatus = domain.BrowserQAPassed
			}
		} else {
			shot.VisualStatus = "baseline"
		}
		return shot
	}

	// Main desktop page checks.
	desktop := browserQADefaultViewports[0]
	routeErrors := []string{}
	if err := qaSetViewport(ctx, client, session, desktop); err != nil {
		return finish(), err
	}
	navBegan := time.Now()
	navErr := qaNavigate(ctx, client, session, targetURL, events)
	if navErr != nil {
		addStep("load", "打开前端预览", navErr.Error(), domain.BrowserQACheckFailed, "", navBegan)
		addCheck("page-load", "load", "页面加载", domain.BrowserQACheckFailed, navErr.Error())
	} else {
		addStep("load", "打开前端预览", targetURL, domain.BrowserQACheckPassed, "", navBegan)
	}
	var desktopProbe qaPageProbe
	_ = qaEvaluate(ctx, client, session, browserQAPageProbeScript, &desktopProbe)
	if navErr == nil {
		if desktopProbe.TextLength == 0 && desktopProbe.RootChildren == 0 {
			addCheck("page-load", "load", "页面加载", domain.BrowserQACheckFailed, "页面已返回但没有可渲染内容（空页面）")
		} else {
			detail := strings.TrimSpace(desktopProbe.Title)
			if detail == "" {
				detail = fmt.Sprintf("页面内容可见（%d 字符）", desktopProbe.TextLength)
			}
			addCheck("page-load", "load", "页面加载", domain.BrowserQACheckPassed, detail)
		}
	}

	// Desktop root screenshot.
	shotBegan := time.Now()
	if desktopShot, err := qaCapture(ctx, client, session); err == nil {
		shot := storeScreenshot("root-desktop", desktop.Label, "desktop", "/", desktopShot)
		result.Report.Screenshots = append(result.Report.Screenshots, shot)
		addStep("screenshot", "截取桌面首页", shot.Label, domain.BrowserQACheckPassed, shot.ScreenshotKey, shotBegan)
	} else {
		addStep("screenshot", "截取桌面首页", err.Error(), domain.BrowserQACheckFailed, "", shotBegan)
		addCheck("screenshot-desktop", "visual", "桌面截图", domain.BrowserQACheckFailed, err.Error())
	}

	// Same-origin preview routes discovered from links on the initial page.
	baseURL, _ := url.Parse(targetURL)
	basePrefix := "/"
	if baseURL != nil {
		basePrefix = baseURL.Path
	}
	routeSeen := map[string]bool{}
	routeCandidates := []string{}
	for _, href := range desktopProbe.Anchors {
		u, err := url.Parse(href)
		if err != nil || baseURL == nil || !strings.EqualFold(u.Scheme, baseURL.Scheme) || !strings.EqualFold(u.Host, baseURL.Host) {
			continue
		}
		if !strings.HasPrefix(u.Path, basePrefix) {
			continue
		}
		u.Fragment = ""
		clean := u.String()
		if clean == targetURL || routeSeen[clean] {
			continue
		}
		lower := strings.ToLower(u.Path)
		if strings.Contains(lower, "logout") || strings.Contains(lower, "signout") || strings.Contains(lower, "/login/") {
			continue
		}
		routeSeen[clean] = true
		routeCandidates = append(routeCandidates, clean)
		if len(routeCandidates) >= 3 {
			break
		}
	}
	for idx, routeURL := range routeCandidates {
		began := time.Now()
		err := qaNavigate(ctx, client, session, routeURL, events)
		var probe qaPageProbe
		if err == nil {
			err = qaEvaluate(ctx, client, session, browserQAPageProbeScript, &probe)
		}
		routeLabel := routeURL
		if u, parseErr := url.Parse(routeURL); parseErr == nil {
			routeLabel = u.Path + u.RawQuery
		}
		if err != nil || (probe.TextLength == 0 && probe.RootChildren == 0) {
			detail := "页面为空"
			if err != nil {
				detail = err.Error()
			}
			routeErrors = append(routeErrors, routeLabel+"："+detail)
			addStep("route", "访问站内路由 "+routeLabel, detail, domain.BrowserQACheckFailed, "", began)
			continue
		}
		stepShotKey := ""
		if data, shotErr := qaCapture(ctx, client, session); shotErr == nil {
			shotName := fmt.Sprintf("route-%d-%s", idx+1, strings.Trim(strings.ReplaceAll(routeLabel, "/", "-"), "-"))
			if len(shotName) > 90 {
				shotName = shotName[:90]
			}
			shot := storeScreenshot(shotName, "路由 "+routeLabel, "desktop", routeLabel, data)
			result.Report.Screenshots = append(result.Report.Screenshots, shot)
			stepShotKey = shot.ScreenshotKey
		}
		addStep("route", "访问站内路由 "+routeLabel, fmt.Sprintf("页面内容可见（%d 字符）", probe.TextLength), domain.BrowserQACheckPassed, stepShotKey, began)
	}
	if len(routeErrors) > 0 {
		addCheck("routes", "routes", "关键路由", domain.BrowserQACheckFailed, browserQADetailList(routeErrors, 4))
	} else {
		detail := "仅检查首页"
		if len(routeCandidates) > 0 {
			detail = fmt.Sprintf("已检查首页及 %d 个站内路由", len(routeCandidates))
		}
		addCheck("routes", "routes", "关键路由", domain.BrowserQACheckPassed, detail)
	}

	// Remaining viewports (tablet + mobile) reload the page under emulation.
	brokenImages := append([]string(nil), desktopProbe.BrokenImages...)
	for _, spec := range browserQADefaultViewports[1:] {
		began := time.Now()
		if err := qaSetViewport(ctx, client, session, spec); err != nil {
			addStep("viewport", "切换视口 "+spec.Label, err.Error(), domain.BrowserQACheckFailed, "", began)
			addCheck("viewport-"+spec.Name, "viewport", spec.Label, domain.BrowserQACheckFailed, err.Error())
			continue
		}
		navErr := qaNavigate(ctx, client, session, targetURL, events)
		var probe qaPageProbe
		if navErr == nil {
			navErr = qaEvaluate(ctx, client, session, browserQAPageProbeScript, &probe)
		}
		if navErr != nil {
			addCheck("viewport-"+spec.Name, "viewport", spec.Label, domain.BrowserQACheckFailed, navErr.Error())
			addStep("viewport", "检查视口 "+spec.Label, navErr.Error(), domain.BrowserQACheckFailed, "", began)
			continue
		}
		brokenImages = append(brokenImages, probe.BrokenImages...)
		if probe.Overflow {
			detail := fmt.Sprintf("页面宽度 %.0fpx 超出视口 %.0fpx，出现横向溢出", probe.ScrollWidth, probe.InnerWidth)
			addCheck("viewport-"+spec.Name, "viewport", spec.Label, domain.BrowserQACheckFailed, detail)
			addStep("viewport", "检查视口 "+spec.Label, detail, domain.BrowserQACheckFailed, "", began)
		} else if probe.TextLength == 0 && probe.RootChildren == 0 {
			detail := "视口切换后页面为空"
			addCheck("viewport-"+spec.Name, "viewport", spec.Label, domain.BrowserQACheckFailed, detail)
			addStep("viewport", "检查视口 "+spec.Label, detail, domain.BrowserQACheckFailed, "", began)
		} else {
			detail := fmt.Sprintf("无横向溢出（%.0f×%.0f），可见 %d 个交互控件", probe.InnerWidth, probe.InnerHeight, probe.VisibleControls)
			addCheck("viewport-"+spec.Name, "viewport", spec.Label, domain.BrowserQACheckPassed, detail)
			if data, err := qaCapture(ctx, client, session); err == nil {
				shot := storeScreenshot("root-"+spec.Name, spec.Label, spec.Name, "/", data)
				result.Report.Screenshots = append(result.Report.Screenshots, shot)
				addStep("viewport", "检查并截图 "+spec.Label, detail, domain.BrowserQACheckPassed, shot.ScreenshotKey, began)
			} else {
				addStep("viewport", "检查视口 "+spec.Label, detail, domain.BrowserQACheckPassed, "", began)
			}
		}
	}

	totalResources, resourceFailures := events.resourceFailures()
	if len(resourceFailures) > 0 {
		addCheck("resources", "resources", "静态资源加载", domain.BrowserQACheckFailed, browserQADetailList(resourceFailures, 6))
	} else if len(brokenImages) > 0 {
		addCheck("resources", "resources", "静态资源加载", domain.BrowserQACheckFailed, browserQADetailList(brokenImages, 6))
	} else {
		addCheck("resources", "resources", "静态资源加载", domain.BrowserQACheckPassed, fmt.Sprintf("已加载 %d 个资源，无失败请求", totalResources))
	}
	result.Report.FailedRequests = append([]string(nil), resourceFailures...)

	apiTotal, apiFailures, apiWarnings := events.apiSummary()
	if len(apiFailures) > 0 {
		addCheck("api", "api", "接口请求", domain.BrowserQACheckFailed, browserQADetailList(apiFailures, 6))
	} else if len(apiWarnings) > 0 {
		addCheck("api", "api", "接口请求", domain.BrowserQACheckWarning, browserQADetailList(apiWarnings, 4))
	} else if apiTotal > 0 {
		addCheck("api", "api", "接口请求", domain.BrowserQACheckPassed, fmt.Sprintf("已检查 %d 个接口请求", apiTotal))
	} else {
		addCheck("api", "api", "接口请求", domain.BrowserQACheckSkipped, "当前页面未发起接口请求")
	}

	consoleErrors := events.consoleMessages()
	result.Report.ConsoleErrors = append([]string(nil), consoleErrors...)
	if len(consoleErrors) > 0 {
		addCheck("console", "console", "控制台错误", domain.BrowserQACheckFailed, browserQADetailList(consoleErrors, 5))
	} else {
		addCheck("console", "console", "控制台错误", domain.BrowserQACheckPassed, "未捕获到 console error 或未处理异常")
	}

	// Aggregate visual regression.
	threshold := opts.VisualThreshold
	if threshold <= 0 {
		threshold = 5
	}
	visualFailures := []string{}
	visualPassed := []string{}
	baselines := 0
	for _, shot := range result.Report.Screenshots {
		switch shot.VisualStatus {
		case "baseline":
			baselines++
		case domain.BrowserQAPassed:
			visualPassed = append(visualPassed, fmt.Sprintf("%s %.2f%%", shot.Label, shot.DiffPercent))
		case domain.BrowserQAFailed:
			visualFailures = append(visualFailures, fmt.Sprintf("%s %.2f%%", shot.Label, shot.DiffPercent))
		}
	}
	if len(result.Report.Screenshots) == 0 {
		addCheck("visual", "visual", "视觉回归与截图对比", domain.BrowserQACheckFailed, "未生成任何截图")
	} else if len(visualFailures) > 0 {
		addCheck("visual", "visual", "视觉回归与截图对比", domain.BrowserQACheckFailed, fmt.Sprintf("超过阈值 %.0f%%：%s", threshold, browserQADetailList(visualFailures, 4)))
	} else if len(visualPassed) > 0 {
		addCheck("visual", "visual", "视觉回归与截图对比", domain.BrowserQACheckPassed, "与基线一致："+browserQADetailList(visualPassed, 4))
	} else {
		addCheck("visual", "visual", "视觉回归与截图对比", domain.BrowserQACheckPassed, fmt.Sprintf("首次运行，已记录 %d 张基线截图", baselines))
	}

	failed := 0
	for _, check := range result.Report.Checks {
		if check.Status == domain.BrowserQACheckFailed {
			failed++
		}
	}
	if failed == 0 {
		result.Report.Status = domain.BrowserQAPassed
	} else {
		result.Report.Status = domain.BrowserQAFailed
	}
	addStep("done", "自动验收完成", fmt.Sprintf("检查 %d 项，失败 %d 项", len(result.Report.Checks), failed), result.Report.Status, "", time.Now())
	// Refresh failure lists after route/viewport navigation too.
	_, result.Report.FailedRequests = events.resourceFailures()
	result.Report.ConsoleErrors = events.consoleMessages()
	return finish(), nil
}
