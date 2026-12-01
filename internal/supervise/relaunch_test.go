package supervise

import (
	"sync"
	"testing"
	"time"
)

// slowProc is a child that takes its time to leave: Stop only asks, and it
// ends when the test says so, as a real program finishing its shutdown.
type slowProc struct {
	pid  int
	exit chan Exit
	done chan struct{}
	once sync.Once
}

func (p *slowProc) PID() int               { return p.pid }
func (p *slowProc) Stop(time.Duration)     {}
func (p *slowProc) Ended() <-chan struct{} { return p.done }
func (p *slowProc) end() {
	p.once.Do(func() { p.exit <- Exit{Signal: "SIGTERM"}; close(p.exit); close(p.done) })
}

// A restart starts the new child only once the old one has ended. Starting
// it at once let the new deskscan say hello while the old connection still
// held the name; rig refused it and quarantined the program (2026-12-01).
func TestARestartWaitsForTheOldChildToEnd(t *testing.T) {
	var mu sync.Mutex
	var procs []*slowProc
	sup := New(Options{
		StopGrace: time.Minute, // the wait must come from the end, not the timer
		Start: func(Spec, map[string]string) (Process, <-chan Exit, error) {
			mu.Lock()
			defer mu.Unlock()
			p := &slowProc{pid: 2000 + len(procs), exit: make(chan Exit, 1), done: make(chan struct{})}
			procs = append(procs, p)
			return p, p.exit, nil
		},
	})
	defer sup.StopAll()
	if err := sup.Declare([]Spec{testSpec("app")}); err != nil {
		t.Fatal(err)
	}
	if _, err := sup.Up("app"); err != nil {
		t.Fatal(err)
	}
	if err := sup.Registered("app"); err != nil {
		t.Fatal(err)
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(procs) }

	if err := sup.Restart("app"); err != nil {
		t.Fatal(err)
	}
	if st, _ := sup.Health("app"); st[0].State != StateStarting {
		t.Fatalf("state %s, want STARTING while the old child leaves", st[0].State)
	}
	time.Sleep(50 * time.Millisecond)
	if n := count(); n != 1 {
		t.Fatalf("%d children while the old one is still running, want 1", n)
	}

	mu.Lock()
	old := procs[0]
	mu.Unlock()
	old.end()
	deadline := time.Now().Add(2 * time.Second)
	for count() != 2 {
		if time.Now().After(deadline) {
			t.Fatal("the new child never started after the old one ended")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st, _ := sup.Health("app"); st[0].State != StateStarting || st[0].PID != 2001 {
		t.Fatalf("after the old child ended: %s pid %d, want STARTING pid 2001", st[0].State, st[0].PID)
	}

	// A stop while the new child waits wins: nothing is started after it.
	if err := sup.Registered("app"); err != nil {
		t.Fatal(err)
	}
	if err := sup.Restart("app"); err != nil {
		t.Fatal(err)
	}
	if err := sup.Stop("app"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	second := procs[1]
	mu.Unlock()
	second.end()
	time.Sleep(50 * time.Millisecond)
	if n := count(); n != 2 {
		t.Fatalf("a stopped program was started again: %d children", n)
	}
}
