package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/borismilner/rig/client"
	"github.com/borismilner/rig/proto/rig/v1/registryv1"
)

// The HANDS OFF strip, the screen's half (plan/05 section 5m, H1-H5). rigd
// holds the one run and its clock; this only draws it and carries his
// answer back. It follows the toasts' footprint ruling: the tray holds one
// long poll on rig.hand.wait, and a run that is not idle starts
// `rigwindow --strip`, which exits a moment after the run is over. When the
// strip cannot start, the countdown goes to the desktop's notifications,
// because silence is consent and a countdown he cannot see is not one.

//go:embed strip.html
var stripPage []byte

var stripChildPID atomic.Int64

const (
	stripMargin         = 6
	defaultStatusAccent = "#769600"
	handPoll            = 55 * time.Second
)

// --- the tray's half ---------------------------------------------------------

// stripWatcher starts the strip when a run begins. running is true while a
// strip process is alive.
type stripWatcher struct {
	spawn    func() (<-chan error, error)
	fallback func(*registryv1.HandState) error
	warn     func(string)

	mu           sync.Mutex
	running      bool
	closed       bool
	lastStatuses string
	statusCount  int
	handActive   bool
}

// seen is called with each state the tray's wait returns.
func (w *stripWatcher) seen(st *registryv1.HandState) {
	active := stripBusy(st)
	w.mu.Lock()
	w.handActive = active
	if active {
		w.closed = false
	}
	count := w.statusCount
	w.mu.Unlock()
	retitleStatusPanel(count, active)
	if !active {
		return
	}
	w.ensureShown(st)
}

func (w *stripWatcher) seenStatuses(statuses []statusJSON) {
	count := len(statuses)
	var fingerprint strings.Builder
	for _, status := range statuses {
		fingerprint.WriteString(status.ID)
		fingerprint.WriteByte(':')
		fingerprint.WriteString(status.Date)
		fingerprint.WriteByte('\n')
	}
	w.mu.Lock()
	w.statusCount = count
	if count == 0 {
		w.lastStatuses = ""
		w.closed = false
	} else if w.lastStatuses != fingerprint.String() {
		w.lastStatuses = fingerprint.String()
		w.closed = false
	}
	closed := w.closed
	handActive := w.handActive
	w.mu.Unlock()
	retitleStatusPanel(count, handActive)
	if count == 0 {
		return
	}
	if closed {
		return
	}
	w.ensureShown(nil)
}

func (w *stripWatcher) ensureShown(st *registryv1.HandState) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.running || w.closed {
		return
	}
	exited, err := w.spawn()
	if err != nil {
		w.warn("the status panel would not start: " + err.Error())
		if st != nil && w.fallback != nil {
			if err := w.fallback(st); err != nil {
				w.warn("the desktop's notification service refused too: " + err.Error())
			}
		}
		return
	}
	w.running = true
	started := time.Now()
	go func() {
		err := <-exited
		w.mu.Lock()
		w.running = false
		w.mu.Unlock()
		if err != nil && time.Since(started) < 5*time.Second {
			w.warn("the HANDS OFF strip died at start, using the desktop's notifications: " + err.Error())
			if st != nil && w.fallback != nil {
				_ = w.fallback(st)
			}
		}
	}()
}

func (w *stripWatcher) restore() {
	w.mu.Lock()
	w.closed = false
	running := w.running
	w.mu.Unlock()
	if running {
		if pid := stripChildPID.Load(); pid > 0 && syscall.Kill(int(pid), syscall.SIGUSR1) == nil {
			return
		}
	}
	w.ensureShown(nil)
}

func (w *stripWatcher) closedByUser() {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
}

func watchStripClose(w *stripWatcher) {
	closed := make(chan os.Signal, 1)
	signal.Notify(closed, syscall.SIGUSR2)
	for range closed {
		w.closedByUser()
	}
}

func watchStatuses(w *stripWatcher) {
	for {
		statuses, _, err := listStatuses()
		if err == nil {
			w.seenStatuses(statuses)
		}
		time.Sleep(time.Second)
	}
}

// stripBusy is true while the strip has something to show: a run, or a grant
// asked for or live, which stays up between two scripts (G3).
func stripBusy(st *registryv1.HandState) bool {
	if g := st.GetGrantPhase(); g == registryv1.HandGrantPhase_HAND_GRANT_PHASE_ASKING || g == registryv1.HandGrantPhase_HAND_GRANT_PHASE_LIVE {
		return true
	}
	return st.GetPhase() != registryv1.HandPhase_HAND_PHASE_IDLE
}

// watchHand is the tray's long poll on the desktop's run.
func watchHand(w *stripWatcher) {
	var after uint64
	for {
		st, err := handWait(after, handPoll)
		if err != nil {
			after = 0 // a restarted rigd counts from 1 again
			time.Sleep(trayRefresh)
			continue
		}
		after = st.GetSeq()
		w.seen(st)
	}
}

// handWait is one rig.hand.wait: the state once its seq passes after, or as
// it is when wait runs out.
func handWait(after uint64, wait time.Duration) (*registryv1.HandState, error) {
	c, err := client.Connect()
	if err != nil {
		return nil, err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), wait+readDeadline)
	defer cancel()
	var resp registryv1.HandWaitResponse
	err = c.Call(ctx, "rig.hand.wait", &registryv1.HandWaitRequest{
		After: after, TimeoutMs: uint32(wait.Milliseconds()), //nolint:gosec // under a minute
	}, &resp)
	return resp.GetState(), err
}

// spawnStrip runs this binary again as the strip.
func spawnStrip() (<-chan error, error) {
	exe, err := selfExecutable()
	if err != nil {
		return nil, err
	}
	//rig:allow nocontextfree: the strip ends itself once the run is over, so its end is the exit channel
	cmd := exec.CommandContext(context.Background(), exe, "--strip")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pid := int64(cmd.Process.Pid)
	stripChildPID.Store(pid)
	exited := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		stripChildPID.CompareAndSwap(pid, 0)
		exited <- err
	}()
	return exited, nil
}

// notifyHand is the fallback: the countdown as an urgent desktop
// notification, with the terminal words that answer it.
func notifyHand(st *registryv1.HandState) error {
	_, err := notifyDesktop(&registryv1.Toast{
		Severity: registryv1.Severity_SEVERITY_URGENT,
		Title:    st.GetHolder() + " asks for the desktop",
		Body:     st.GetReason() + "\nrig hand hold, or rig hand decline, in a terminal",
	})
	return err
}

// --- the strip's half --------------------------------------------------------

// stripJSON is the state as the page draws it. Every duration is worked out
// here from rigd's clock, so the page never compares two clocks.
type stripJSON struct {
	Phase    string `json:"phase"`
	Holder   string `json:"holder"`
	Reason   string `json:"reason"`
	Activity string `json:"activity"`
	Note     string `json:"note"`
	Ended    string `json:"ended"`
	// ASKING: until it drives. HELD: until the hold declines. PAUSED: until
	// the pause stops the run.
	LeftMs   int64 `json:"left_ms"`
	WindowMs int64 `json:"window_ms"`
	// HELD: what was left of the countdown when he held it.
	HeldMs int64 `json:"held_ms"`
	// DRIVING and PAUSED: since the run started driving.
	SinceMs int64 `json:"since_ms"`
	// A grant (G1-G8), beside the run or alone: who, why, the window, and the
	// seconds left, worked out here as the others are. GrantPhase is "asking"
	// or "live", empty when there is none.
	GrantPhase    string               `json:"grant_phase"`
	GrantSeat     string               `json:"grant_seat"`
	GrantReason   string               `json:"grant_reason"`
	GrantScope    string               `json:"grant_scope"`
	GrantLeftMs   int64                `json:"grant_left_ms"`
	GrantWindowMs int64                `json:"grant_window_ms"`
	Statuses      []statusJSON         `json:"statuses"`
	Accent        string               `json:"accent"`
	FontSizes     statusPanelFontSizes `json:"font_sizes"`
	AtTop         bool                 `json:"at_top"`
}

type statusPanelFontSizes struct {
	Body   int `json:"body"`
	Title  int `json:"title"`
	Detail int `json:"detail"`
}

type statusPanelSettings struct {
	Accent    string
	FontSizes statusPanelFontSizes
}

func defaultStatusPanelSettings() statusPanelSettings {
	return statusPanelSettings{
		Accent:    defaultStatusAccent,
		FontSizes: statusPanelFontSizes{Body: 14, Title: 15, Detail: 12},
	}
}

type statusJSON struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Owner    string `json:"owner"`
	Severity string `json:"severity"`
	Icon     string `json:"icon"`
	Time     string `json:"time"`
	Date     string `json:"date"`
}

// stripFeed is the strip's state between rigd and the page.
type stripFeed struct {
	mu            sync.Mutex
	st            *registryv1.HandState
	idleAt        time.Time // when the run was last seen go idle
	answer        func(registryv1.HandAction) error
	minimise      func()
	close         func()
	statuses      []statusJSON
	statusesReady bool
	settings      statusPanelSettings
	atTop         bool
	height        int
}

func (f *stripFeed) set(st *registryv1.HandState, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	idle := !stripBusy(st)
	switch {
	case !idle:
		f.idleAt = time.Time{}
	case f.idleAt.IsZero():
		f.idleAt = now
	}
	f.st = st
}

// done is true after the first status poll finds no updates and the hand is idle.
func (f *stripFeed) done() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.statusesReady && len(f.statuses) == 0 && !f.idleAt.IsZero()
}

func (f *stripFeed) setStatuses(statuses []statusJSON) {
	f.mu.Lock()
	f.statuses = statuses
	f.statusesReady = true
	f.mu.Unlock()
}

func (f *stripFeed) setSettings(settings statusPanelSettings) {
	defaults := defaultStatusPanelSettings()
	if !validStatusAccent(settings.Accent) {
		settings.Accent = defaults.Accent
	}
	if !validStatusFontSize(settings.FontSizes.Body) {
		settings.FontSizes.Body = defaults.FontSizes.Body
	}
	if !validStatusFontSize(settings.FontSizes.Title) {
		settings.FontSizes.Title = defaults.FontSizes.Title
	}
	if !validStatusFontSize(settings.FontSizes.Detail) {
		settings.FontSizes.Detail = defaults.FontSizes.Detail
	}
	f.mu.Lock()
	f.settings = settings
	f.mu.Unlock()
}

func (f *stripFeed) view(now time.Time) stripJSON {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.st
	out := stripJSON{
		Phase:  strings.ToLower(strings.TrimPrefix(st.GetPhase().String(), "HAND_PHASE_")),
		Holder: st.GetHolder(), Reason: st.GetReason(), Activity: st.GetActivity(), Note: st.GetNote(), Ended: st.GetEnded(),
		WindowMs: int64(st.GetWindowMs()), HeldMs: int64(st.GetLeftMs()),
		Statuses: append([]statusJSON(nil), f.statuses...), Accent: f.settings.Accent,
		FontSizes: f.settings.FontSizes, AtTop: f.atTop,
	}
	if dl := st.GetDeadlineUnixNano(); dl != 0 {
		out.LeftMs = max(time.Duration(dl-now.UnixNano()), 0).Milliseconds()
	}
	if d := st.GetDrivingUnixNano(); d != 0 {
		out.SinceMs = max(now.Sub(time.Unix(0, d)), 0).Milliseconds()
	}
	switch st.GetGrantPhase() {
	case registryv1.HandGrantPhase_HAND_GRANT_PHASE_ASKING:
		out.GrantPhase = "asking"
	case registryv1.HandGrantPhase_HAND_GRANT_PHASE_LIVE:
		out.GrantPhase = "live"
	}
	if out.GrantPhase != "" {
		out.GrantSeat, out.GrantReason, out.GrantScope = st.GetGrantSeat(), st.GetGrantReason(), st.GetGrantScope()
		out.GrantLeftMs = max(time.Duration(st.GetGrantDeadlineUnixNano()-now.UnixNano()), 0).Milliseconds()
		out.GrantWindowMs = int64(st.GetGrantWindowMs())
	}
	return out
}

// stripActions are the page's buttons, by the word each posts.
var stripActions = map[string]registryv1.HandAction{
	"allow": registryv1.HandAction_HAND_ACTION_ALLOW, "decline": registryv1.HandAction_HAND_ACTION_DECLINE,
	"hold": registryv1.HandAction_HAND_ACTION_HOLD, "pause": registryv1.HandAction_HAND_ACTION_PAUSE,
	"resume": registryv1.HandAction_HAND_ACTION_RESUME, "stop": registryv1.HandAction_HAND_ACTION_STOP,
	"accept": registryv1.HandAction_HAND_ACTION_GRANT_ACCEPT,
}

// ServeHTTP is the page's only door to Go.
func (f *stripFeed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/", "/strip.html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(stripPage)
	case "/strip/poll":
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(f.view(time.Now()))
	case "/strip/answer":
		action, ok := stripActions[r.URL.Query().Get("action")]
		if r.Method != http.MethodPost || !ok || f.answer == nil {
			http.Error(w, "answer is POST with a known action", http.StatusBadRequest)
			return
		}
		if err := f.answer(action); err != nil {
			http.Error(w, err.Error(), http.StatusConflict) // the page shows it on the bar
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case "/strip/edge":
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		f.mu.Lock()
		f.atTop = !f.atTop
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case "/strip/minimize": //nolint:misspell // Public route used by strip.html.
		if r.Method != http.MethodPost || f.minimise == nil {
			http.Error(w, "minimise is POST", http.StatusBadRequest)
			return
		}
		f.minimise()
		w.WriteHeader(http.StatusNoContent)
	case "/strip/close":
		if r.Method != http.MethodPost || f.close == nil {
			http.Error(w, "close is POST", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		f.close()
	case "/strip/resize":
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Height int `json:"height"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil || req.Height < 64 || req.Height > 720 {
			http.Error(w, "height must be 64 to 720 pixels", http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.height = req.Height
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case "/strip/status/remove":
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		if err := removeStatus(r.URL.Query().Get("id")); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

// answerHand files his answer. The strip's connection is neither a program
// nor an agent, which is what rigd lets answer (H5).
func answerHand(a registryv1.HandAction) error {
	c, err := client.Connect()
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), readDeadline)
	defer cancel()
	return c.Call(ctx, "rig.hand.answer", &registryv1.HandAnswerRequest{Action: a}, &registryv1.HandAnswerResponse{})
}

func listStatuses() ([]statusJSON, statusPanelSettings, error) {
	settings := defaultStatusPanelSettings()
	c, err := client.Connect()
	if err != nil {
		return nil, settings, err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), readDeadline)
	defer cancel()
	var resp registryv1.StatusListResponse
	if err := c.Call(ctx, "rig.status.list", &registryv1.StatusListRequest{}, &resp); err != nil {
		return nil, settings, err
	}
	out := make([]statusJSON, 0, len(resp.GetStatuses()))
	for _, s := range resp.GetStatuses() {
		updated := time.Unix(0, s.GetUpdatedUnixNano()).Local()
		out = append(out, statusJSON{
			ID: s.GetId(), Text: s.GetText(), Owner: s.GetOwner(),
			Severity: s.GetSeverity(), Icon: s.GetIcon(),
			Time: updated.Format("15:04:05"), Date: updated.Format(time.RFC3339Nano),
		})
	}
	var config registryv1.ConfigGetResponse
	if err := c.Call(ctx, "rig.config.get", &registryv1.ConfigGetRequest{Prefix: "display.status_panel_"}, &config); err == nil {
		for _, value := range config.GetValues() {
			if value.GetWinner() == nil {
				continue
			}
			raw := []byte(value.GetWinner().GetValueJson())
			switch value.GetKey() {
			case "display.status_panel_accent":
				var configured string
				if json.Unmarshal(raw, &configured) == nil && validStatusAccent(configured) {
					settings.Accent = configured
				}
			case "display.status_panel_font_size":
				_ = json.Unmarshal(raw, &settings.FontSizes.Body)
			case "display.status_panel_title_font_size":
				_ = json.Unmarshal(raw, &settings.FontSizes.Title)
			case "display.status_panel_detail_font_size":
				_ = json.Unmarshal(raw, &settings.FontSizes.Detail)
			}
		}
	}
	return out, settings, nil
}

func validStatusAccent(value string) bool {
	if len(value) != 7 || value[0] != '#' {
		return false
	}
	for _, r := range value[1:] {
		if ('0' > r || r > '9') && ('a' > r || r > 'f') && ('A' > r || r > 'F') {
			return false
		}
	}
	return true
}

func validStatusFontSize(value int) bool { return value >= 10 && value <= 32 }

func removeStatus(id string) error {
	c, err := client.Connect()
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), readDeadline)
	defer cancel()
	return c.Call(ctx, "rig.status.remove", &registryv1.StatusRemoveRequest{Id: id}, &registryv1.StatusRemoveResponse{})
}

// runStrip is the strip process: one frameless, always-on-top bar, never
// under the hand (H6), gone once the run is over.
func runStrip() error {
	//rig:allow nocontextfree: the strip lives until the run is over, so its end is app.Quit rather than a deadline
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	feed := &stripFeed{st: &registryv1.HandState{}, answer: answerHand, settings: defaultStatusPanelSettings()}
	// XWayland, so the window can refuse focus and be placed: strip_gtk.go.
	if os.Getenv("GDK_BACKEND") == "" {
		_ = os.Setenv("GDK_BACKEND", "x11")
	}
	app := application.New(application.Options{
		Name:     "rig hands off",
		Assets:   application.AssetOptions{Handler: feed},
		LogLevel: slog.LevelWarn,
	})
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:          "Rig HANDS OFF",
		Width:          1024,
		Height:         112,
		Hidden:         true,
		Frameless:      true,
		AlwaysOnTop:    true,
		DisableResize:  true,
		BackgroundType: application.BackgroundTypeTransparent,
		Linux:          application.LinuxWindow{WindowIsTranslucent: true},
		URL:            "/strip.html",
	})
	spot := &stripSpot{height: 112}
	feed.minimise = func() { application.InvokeSync(func() { win.Hide() }) }
	feed.close = func() {
		_ = syscall.Kill(os.Getppid(), syscall.SIGUSR2)
		app.Quit()
	}
	restore := make(chan os.Signal, 1)
	signal.Notify(restore, syscall.SIGUSR1)
	go func() {
		for range restore {
			application.InvokeSync(func() {
				win.Show()
				if spot.placed {
					stripMove(win, spot.physical(spot.x), spot.physical(spot.y()))
				}
			})
		}
	}()
	go func() {
		var after uint64
		initial := true
		for ctx.Err() == nil {
			wait := handPoll
			if initial {
				// hand.wait with a zero timeout returns the current snapshot.
				// Seed idleAt immediately so an empty panel can close without
				// waiting for the first long poll to time out.
				wait = 0
			}
			st, err := handWait(after, wait)
			if err != nil {
				// rigd gone: nothing can drive, so the strip has nothing
				// to guard. It says so by ending.
				feed.set(&registryv1.HandState{Phase: registryv1.HandPhase_HAND_PHASE_IDLE, Ended: "rig stopped"}, time.Now())
				time.Sleep(time.Second)
				after = 0
				initial = true
				continue
			}
			initial = false
			after = st.GetSeq()
			feed.set(st, time.Now())
		}
	}()
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				statuses, settings, err := listStatuses()
				if err != nil {
					feed.setStatuses(nil)
				} else {
					feed.setStatuses(statuses)
					feed.setSettings(settings)
				}
			}
		}
	}()
	go func() {
		defer spot.close()
		tick := time.NewTicker(40 * time.Millisecond)
		defer tick.Stop()
		for range tick.C {
			feed.mu.Lock()
			height := feed.height
			atTop := feed.atTop
			feed.mu.Unlock()
			if height > 0 && height != spot.height {
				spot.height = height
				spot.resize(app, win)
			}
			if spot.placed && atTop != spot.atTop {
				p, has := feed.aim()
				if has && spot.coversAt(p, atTop) {
					// Keep the panel off the active target. The next aim change
					// gives the requested edge another chance.
					feed.mu.Lock()
					feed.atTop = spot.atTop
					feed.mu.Unlock()
				} else {
					spot.atTop = atTop
					spot.move(win)
				}
			}
			if feed.done() {
				app.Quit()
				return
			}
			if !spot.placed && !spot.place(app, win) {
				continue
			}
			p, has := feed.aim()
			spot.dodge(win, p, has)
			feed.mu.Lock()
			feed.atTop = spot.atTop
			feed.mu.Unlock()
		}
	}()
	return app.Run()
}

// aim is the point a step waits on, if any.
func (f *stripFeed) aim() (stripPt, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !stripBusy(f.st) {
		return stripPt{}, false
	}
	return stripPt{int(f.st.GetAimX()), int(f.st.GetAimY())}, f.st.GetHasAim()
}

type stripPt struct{ x, y int }

// stripSpot is where the strip is and where it may go: the bottom centre of
// the work area by his panel, or the top centre when the hand needs the
// bottom (H6, his choice on 2026-10-01). It reports every move to rigd on
// one held connection, which rigd forgets when the strip exits.
type stripSpot struct {
	placed      bool
	x, top, bot int
	atTop       bool
	height      int
	width       int
	scale       float32
	c           *client.Client
}

// x and y stay in logical screen coordinates for aim checks and rigd. The
// X11 override-redirect window uses physical pixels, so convert only at the
// GTK/X11 boundary.
func (s *stripSpot) physical(v int) int {
	if s.scale <= 0 {
		return v
	}
	return int(math.Round(float64(v) * float64(s.scale)))
}

func (s *stripSpot) y() int {
	if s.atTop {
		return s.top
	}
	return s.bot
}

// covers is true when p is under the strip; rigd pads it, so this need not.
func (s *stripSpot) covers(p stripPt) bool {
	return s.coversAt(p, s.atTop)
}

func (s *stripSpot) coversAt(p stripPt, top bool) bool {
	y := s.bot
	if top {
		y = s.top
	}
	return p.x >= s.x && p.x < s.x+s.width && p.y >= y && p.y < y+s.height
}

// place puts the bar at the bottom centre of the primary work area.
func (s *stripSpot) place(app *application.App, win *application.WebviewWindow) bool {
	scr := app.Screen.GetPrimary()
	if scr == nil {
		return false
	}
	s.scale = scr.ScaleFactor
	wa := scr.WorkArea
	if x11, ok := application.InvokeSyncWithResult(func() workArea {
		r, ok := x11WorkArea()
		return workArea{r, ok}
	}).get(); ok && x11.Width > 0 && x11.Height > 0 {
		wa = x11
	}
	s.x, s.width = wa.X, wa.Width
	if s.height <= 0 {
		s.height = 112
	}
	s.top, s.bot = wa.Y+stripMargin, wa.Y+wa.Height-s.height-stripMargin
	win.SetSize(s.width, s.height)
	themeOnce.Do(func() { application.InvokeSync(clearThemeBackground) })
	if !application.InvokeSyncWithResult(func() bool {
		return stripNoFocus(win, s.physical(s.x), s.physical(s.y()))
	}) {
		fmt.Fprintln(os.Stderr, "rigwindow: the HANDS OFF strip is not an X11 window, so it cannot refuse the keyboard")
	}
	win.Show()
	// Wails/GTK maps the window after the pre-map XMoveWindow above. The
	// window manager can assign its default placement during that map, which
	// leaves the strip floating in the middle of the screen. Reapply the
	// override-redirect position after Show has completed so the first visible
	// frame is on the requested screen edge.
	application.InvokeSync(func() { stripMove(win, s.physical(s.x), s.physical(s.y())) })
	s.placed = true
	s.report()
	return true
}

// dodge moves the strip to the other edge when the point a step waits on is
// under it, and tells rigd where it went, which is what lets the step go on.
func (s *stripSpot) dodge(win *application.WebviewWindow, p stripPt, has bool) {
	if !has || !s.covers(p) {
		return
	}
	next := !s.atTop
	// Keep the UI's manual edge control synchronised with the safety move.
	// The window may move only after confirming the other edge clears the aim.
	if s.coversAt(p, next) {
		return // a strip on either edge covers it: rigd refuses the step
	}
	s.atTop = next
	// The render state is updated by the caller's subsequent poll; set it via
	// the feed in the ticker loop.
	s.move(win)
	s.report()
}

// report tells rigd the strip's rect, dialling again if the held connection
// was lost.
func (s *stripSpot) report() {
	for range 2 {
		if s.c == nil {
			c, err := client.Connect()
			if err != nil {
				return
			}
			s.c = c
		}
		ctx, cancel := context.WithTimeout(context.Background(), readDeadline)
		err := s.c.Call(ctx, "rig.hand.strip", &registryv1.HandStripRequest{
			X: int32(s.x), Y: int32(s.y()), Width: int32(s.width), Height: int32(s.height), //nolint:gosec // screen coordinates
		}, &registryv1.HandStripResponse{})
		cancel()
		if err == nil {
			return
		}
		fmt.Fprintln(os.Stderr, "rigwindow: rigd did not take the strip's place: "+err.Error())
		s.close()
	}
}

func (s *stripSpot) move(win *application.WebviewWindow) {
	application.InvokeSync(func() { stripMove(win, s.physical(s.x), s.physical(s.y())) })
	s.report()
}

func (s *stripSpot) resize(app *application.App, win *application.WebviewWindow) {
	scr := app.Screen.GetPrimary()
	if scr == nil {
		return
	}
	s.scale = scr.ScaleFactor
	wa := scr.WorkArea
	if x11, ok := application.InvokeSyncWithResult(func() workArea { r, ok := x11WorkArea(); return workArea{r, ok} }).get(); ok && x11.Width > 0 && x11.Height > 0 {
		wa = x11
	}
	s.x, s.width = wa.X, wa.Width
	s.height = min(s.height, max(64, wa.Height-2*stripMargin))
	s.top, s.bot = wa.Y+stripMargin, wa.Y+wa.Height-s.height-stripMargin
	win.SetSize(s.width, s.height)
	if !s.placed {
		return
	}
	s.move(win)
}

func (s *stripSpot) close() {
	if s.c != nil {
		_ = s.c.Close()
		s.c = nil
	}
}

func (w *stripWatcher) isRunning() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.running
}
