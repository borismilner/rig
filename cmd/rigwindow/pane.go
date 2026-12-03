package main

// A program brings its own pane forward (plan/11 requirement 5, as amended
// 2026-11-27): after a user action elsewhere - deskscan importing a scan
// sent from the phone - the program publishes <its id>.pane.show, rig
// repeats it as pane.show with the program as its source, and the tray opens
// the window on that program's pane.
//
// Only the source is trusted. rig sets it from the publishing connection, so
// no program can open another's pane, and the payload is never read.

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/borismilner/rig/client"
	"github.com/borismilner/rig/proto/rig/v1/registryv1"
)

const (
	paneShowKind = "pane.show"
	paneLine     = "pane"
	paneEvent    = "rig:pane"
	// paneFresh is how old a pane.show may be and still open the window. A
	// tray that starts, or reconnects after rigd restarted, must not replay
	// what was asked while it was away.
	paneFresh = 2 * time.Minute
)

// paneRetry is the pause after a failed wait; a test shortens it.
var paneRetry = trayRefresh

// paneWaiter is one rig.events.wait on pane.show; a test replaces it.
type paneWaiter func(after, epoch uint64, timeout time.Duration) (*registryv1.EventsWaitResponse, error)

// watchPanes opens the window on every fresh pane.show. Its first answer
// only primes the cursor, so starting the tray never opens a window.
func watchPanes(wait paneWaiter, show func(program string), stop <-chan struct{}) {
	var after, epoch uint64
	primed := false
	for {
		select {
		case <-stop:
			return
		default:
		}
		timeout := 50 * time.Second
		if !primed {
			timeout = 0
		}
		resp, err := wait(after, epoch, timeout)
		if err != nil {
			primed, after, epoch = false, 0, 0
			select {
			case <-stop:
				return
			case <-time.After(paneRetry):
			}
			continue
		}
		if primed {
			now := time.Now()
			for _, program := range panesToShow(resp.GetEvents(), now) {
				// tools/scan-timing.sh: rigd's relay to this tray.
				fmt.Fprintf(os.Stderr, "scan-timing source=rigwindow stage=relay program=%s age_ms=%d\n",
					program, paneAge(resp.GetEvents(), program, now).Milliseconds())
				show(program)
			}
		}
		primed, after, epoch = true, resp.GetLatest(), resp.GetEpoch()
	}
}

// panesToShow is the programs whose pane to bring forward, once each and in
// order: rig's own kind, a program as its source, and recent.
func panesToShow(events []*registryv1.Event, now time.Time) []string {
	var out []string
	seen := map[string]bool{}
	for _, ev := range events {
		src := ev.GetSource()
		if ev.GetKind() != paneShowKind || src == "" || src == "rig" || seen[src] {
			continue
		}
		if now.Sub(time.Unix(0, ev.GetAtUnixNano())) > paneFresh {
			continue
		}
		seen[src] = true
		out = append(out, src)
	}
	return out
}

// paneAge is how old the newest pane.show from program is.
func paneAge(events []*registryv1.Event, program string, now time.Time) time.Duration {
	var newest int64
	for _, ev := range events {
		if ev.GetKind() == paneShowKind && ev.GetSource() == program && ev.GetAtUnixNano() > newest {
			newest = ev.GetAtUnixNano()
		}
	}
	return now.Sub(time.Unix(0, newest))
}

func paneWait(after, epoch uint64, timeout time.Duration) (*registryv1.EventsWaitResponse, error) {
	c, err := client.Connect()
	if err != nil {
		return nil, err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), timeout+readDeadline)
	defer cancel()
	var resp registryv1.EventsWaitResponse
	err = c.Call(ctx, "rig.events.wait", &registryv1.EventsWaitRequest{
		After: after, Epoch: epoch, Kinds: []string{paneShowKind}, TimeoutMs: uint32(timeout.Milliseconds()), //nolint:gosec // at most 50 s
	}, &resp)
	return &resp, err
}
