package main

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/borismilner/rig/proto/rig/v1/registryv1"
)

func paneEv(kind, source string, at time.Time) *registryv1.Event {
	return &registryv1.Event{Kind: kind, Source: source, AtUnixNano: at.UnixNano()}
}

// Only rig's kind, with a program as its source, recent, once per program.
func TestOnlyAFreshPaneShowFromAProgramOpensItsPane(t *testing.T) {
	now := time.Now()
	got := panesToShow([]*registryv1.Event{
		paneEv("pane.show", "deskscan", now),
		paneEv("pane.show", "deskscan", now),
		paneEv("deskscan.pane.show", "deskscan", now),
		paneEv("pane.show", "", now),
		paneEv("pane.show", "rig", now),
		paneEv("pane.show", "ledger", now.Add(-paneFresh-time.Second)),
		paneEv("pane.show", "abacus", now.Add(-time.Second)),
	}, now)
	if strings.Join(got, ",") != "deskscan,abacus" {
		t.Fatalf("panes %v, want deskscan then abacus", got)
	}
}

// The first answer only primes: what rig held before the tray asked does
// not open a window. What comes after it does, and a lost daemon primes
// again rather than replaying.
func TestTheWatcherPrimesBeforeItOpensAnything(t *testing.T) {
	now := time.Now()
	answers := []struct {
		resp *registryv1.EventsWaitResponse
		err  error
	}{
		{&registryv1.EventsWaitResponse{Latest: 5, Epoch: 1, Events: []*registryv1.Event{paneEv("pane.show", "old", now)}}, nil},
		{&registryv1.EventsWaitResponse{Latest: 6, Epoch: 1, Events: []*registryv1.Event{paneEv("pane.show", "deskscan", now)}}, nil},
		{nil, errors.New("rigd restarted")},
		{&registryv1.EventsWaitResponse{Latest: 2, Epoch: 2, Events: []*registryv1.Event{paneEv("pane.show", "replayed", now)}}, nil},
		{&registryv1.EventsWaitResponse{Latest: 3, Epoch: 2, Events: []*registryv1.Event{paneEv("pane.show", "after", now)}}, nil},
	}
	var (
		mu      sync.Mutex
		calls   []string
		shown   []string
		stop    = make(chan struct{})
		stopped sync.Once
	)
	wait := func(after, epoch uint64, timeout time.Duration) (*registryv1.EventsWaitResponse, error) {
		mu.Lock()
		defer mu.Unlock()
		i := len(calls)
		calls = append(calls, strings.Join([]string{time.Duration(after).String(), time.Duration(epoch).String(), timeout.String()}, " "))
		if i >= len(answers) {
			stopped.Do(func() { close(stop) })
			return nil, errors.New("done")
		}
		return answers[i].resp, answers[i].err
	}
	old := paneRetry
	paneRetry = time.Millisecond
	defer func() { paneRetry = old }()
	watchPanes(wait, func(p string) { shown = append(shown, p) }, stop)

	if strings.Join(shown, ",") != "deskscan,after" {
		t.Fatalf("shown %v, want deskscan then after", shown)
	}
	// Primes wait 0; a primed wait parks and carries the cursor.
	if calls[0] != "0s 0s 0s" || calls[1] != "5ns 1ns 50s" || calls[3] != "0s 0s 0s" || calls[4] != "2ns 2ns 50s" {
		t.Fatalf("calls %q", calls)
	}
}

// The tray's pane line names the program, is taken once, and needs a name.
func TestThePaneLineNamesTheProgramAndThePageTakesItOnce(t *testing.T) {
	var events []string
	readTray(strings.NewReader("pane\npane  \npane a b\npanex deskscan\npane deskscan\n"), func(e string) { events = append(events, e) }) //nolint:dupword // repeated lines are the input under test
	if strings.Join(events, ",") != paneEvent {
		t.Fatalf("events %v, want one %s", events, paneEvent)
	}
	if got := (RigService{}).TakePane(); got != "deskscan" {
		t.Fatalf("page took %q", got)
	}
	if got := (RigService{}).TakePane(); got != "" {
		t.Fatalf("taken twice: %q", got)
	}
}

// showPane never closes: it starts a window when there is none and asks an
// open one.
func TestShowPaneStartsOrAsksAndNeverCloses(t *testing.T) {
	f := newFakeSpawner(t, nil)
	s := newSupervisor(f.spawn, func(string) {})
	s.showPane("deskscan")
	s.showPane("ledger")
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.started) != 1 {
		t.Fatalf("%d windows started, want 1", len(f.started))
	}
	w := f.started[0]
	if w.stops != 0 || strings.Join(w.panes, ",") != "deskscan,ledger" {
		t.Fatalf("stops %d panes %v", w.stops, w.panes)
	}
	// A program opened it, so it comes up without the keyboard (typing
	// meant elsewhere deleted deskscan scans, 2026-12-01).
	if !w.unasked {
		t.Fatal("a window opened for a pane was started as if he clicked")
	}
}

// A click opens a window that takes the keyboard, as before.
func TestAClickOpensAWindowThatTakesTheKeyboard(t *testing.T) {
	f := newFakeSpawner(t, nil)
	s := newSupervisor(f.spawn, func(string) {})
	s.toggle()
	s.mu.Lock()
	p := s.proc
	s.mu.Unlock()
	p.stop()
	f.mu.Lock()
	clicked := f.started[0]
	f.mu.Unlock()
	clicked.exit()
	waitUntil(t, func() bool { return !s.open() })
	s.showNeeds()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.started) != 2 || f.started[0].unasked || f.started[1].unasked {
		t.Fatalf("a click or Needs you started a window without the keyboard: %d started", len(f.started))
	}
}
