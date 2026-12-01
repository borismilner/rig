package main

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeWindow is a window process the test ends by hand.
type fakeWindow struct {
	stops  int
	asked  int
	panes  []string
	exited chan struct{}
	once   sync.Once
	// unasked is how it was started: by a program (true) or a click.
	unasked bool
}

func (f *fakeWindow) stop() { f.stops++ }

func (f *fakeWindow) needs() { f.asked++ }

func (f *fakeWindow) pane(program string) { f.panes = append(f.panes, program) }

// exit ends the fake window, once however often it is asked.
func (f *fakeWindow) exit() { f.once.Do(func() { close(f.exited) }) }

type fakeSpawner struct {
	mu      sync.Mutex
	started []*fakeWindow
	fail    error
}

// newFakeSpawner ends every window it started when the test does, so the
// supervisor's watcher for each one returns: a window left open by a test is
// a goroutine the package's goleak check refuses.
func newFakeSpawner(t *testing.T, fail error) *fakeSpawner {
	f := &fakeSpawner{fail: fail}
	t.Cleanup(func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, w := range f.started {
			w.exit()
		}
	})
	return f
}

func (f *fakeSpawner) spawn(unasked bool) (windowProcess, <-chan struct{}, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return nil, nil, f.fail
	}
	w := &fakeWindow{exited: make(chan struct{}), unasked: unasked}
	f.started = append(f.started, w)
	return w, w.exited, nil
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met in 2s")
}

func TestTheFirstClickStartsOneWindowAndTheSecondAsksItToClose(t *testing.T) {
	f := newFakeSpawner(t, nil)
	// Atomic: onChange runs on the supervisor's watcher goroutine, after it
	// releases its lock, so a plain int here raced with the read below.
	var changes atomic.Int32
	s := newSupervisor(f.spawn, func(string) { t.Fatal("no warning expected") })
	s.onChange = func() { changes.Add(1) }

	s.toggle()
	if len(f.started) != 1 || !s.open() {
		t.Fatalf("after one click: %d windows started, open=%v", len(f.started), s.open())
	}
	s.toggle()
	if len(f.started) != 1 {
		t.Fatalf("the second click started another window: %d", len(f.started))
	}
	if f.started[0].stops != 1 {
		t.Fatalf("the second click should ask the window to stop once, got %d", f.started[0].stops)
	}
	// Still open: the process has not gone yet, and the menu must say so.
	if !s.open() {
		t.Fatal("open() went false before the process ended")
	}
	f.started[0].exit()
	waitUntil(t, func() bool { return !s.open() })
	waitUntil(t, func() bool { return changes.Load() >= 2 })
	if n := changes.Load(); n < 2 {
		t.Fatalf("onChange fired %d times, want at least the start and the end", n)
	}
}

func TestAWindowClosedFromItsOwnTitleBarIsNoticed(t *testing.T) {
	// The user closes the window with the WM; nobody clicked the tray. The
	// child exits, and the tray has to learn it without being told.
	f := newFakeSpawner(t, nil)
	s := newSupervisor(f.spawn, func(string) {})
	s.toggle()
	f.started[0].exit()
	waitUntil(t, func() bool { return !s.open() })
	s.toggle()
	if len(f.started) != 2 {
		t.Fatalf("after the window closed itself the next click must open a new one, started=%d", len(f.started))
	}
}

func TestAWindowThatWillNotStartLeavesTheTrayUpAndSaysWhy(t *testing.T) {
	f := newFakeSpawner(t, errors.New("no such file"))
	var warned string
	s := newSupervisor(f.spawn, func(msg string) { warned = msg })
	s.toggle()
	if s.open() {
		t.Fatal("a failed start must not count as an open window")
	}
	if !strings.Contains(warned, "no such file") {
		t.Fatalf("the warning must carry the cause, got %q", warned)
	}
}

func TestTheMenuRowSaysWhatTheClickWillDo(t *testing.T) {
	if got := windowTitle(false); got != "Show Rig" {
		t.Fatalf("closed: %q", got)
	}
	if got := windowTitle(true); got != "Close Rig" {
		t.Fatalf("open: %q", got)
	}
}

func TestSelfExecutableSurvivesAnInstallUnderneathIt(t *testing.T) {
	exe, err := selfExecutable()
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasSuffix(exe, " (deleted)") {
		t.Fatalf("the deleted suffix must be stripped: %q", exe)
	}
	if exe == "" {
		t.Fatal("empty executable path")
	}
}

// Requirement 25: while something waits, the click takes him to Needs you,
// so it starts a window when there is none and never closes one.
func TestTheNeedsClickOpensOnNeedsYouAndNeverCloses(t *testing.T) {
	f := newFakeSpawner(t, nil)
	s := newSupervisor(f.spawn, func(string) { t.Fatal("no warning expected") })

	s.showNeeds()
	if len(f.started) != 1 || f.started[0].asked != 1 {
		t.Fatalf("with no window: %d started, asked %d", len(f.started), f.started[0].asked)
	}
	s.showNeeds()
	w := f.started[0]
	if len(f.started) != 1 || w.asked != 2 || w.stops != 0 {
		t.Fatalf("with a window open: %d started, asked %d, stopped %d", len(f.started), w.asked, w.stops)
	}
}

func TestTheNeedsClickOnAWindowThatWillNotStartOnlyWarns(t *testing.T) {
	f := newFakeSpawner(t, errors.New("no display"))
	var warned string
	s := newSupervisor(f.spawn, func(m string) { warned = m })
	s.showNeeds()
	if s.open() || !strings.Contains(warned, "no display") {
		t.Fatalf("open=%v warned=%q", s.open(), warned)
	}
}
