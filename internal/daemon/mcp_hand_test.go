package daemon

import (
	"testing"
	"time"

	registryv1 "github.com/borismilner/rig/proto/rig/v1/registryv1"
)

// Every agent-door tool call is its own in-memory connection, so a run owned
// by the connection could not be stepped or released by the next call and
// stayed DRIVING (2026-12-01, cleared only by `rig hand stop`). The run
// belongs to the session's occupancy: a later call in the same session
// steps it and releases it.
func TestAnAgentStepsAndReleasesItsRunAcrossCalls(t *testing.T) {
	d := mailDaemon(t)
	ctx := ctx5(t)
	agent := mailAgent(t, d, "driver")

	phase := func() registryv1.HandPhase {
		d.hand.mu.Lock()
		defer d.hand.mu.Unlock()
		return d.hand.snapshot().GetPhase()
	}
	// He lets it start, from the desktop, as soon as it asks.
	go func() {
		for i := 0; i < 500 && phase() != registryv1.HandPhase_HAND_PHASE_ASKING; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		_, _ = d.hand.answer(registryv1.HandAction_HAND_ACTION_ALLOW)
	}()

	got := resultOf(t, callTool(ctx, t, agent, "hand_request", map[string]any{"countdownMs": 10000, "reason": "a test"}))
	if st, _ := got["state"].(map[string]any); st["phase"] != "HAND_PHASE_DRIVING" {
		t.Fatalf("the run is not driving after he allowed it: %v", got)
	}
	callTool(ctx, t, agent, "hand_step", map[string]any{"activity": "click 1"})
	callTool(ctx, t, agent, "hand_release", nil)
	if p := phase(); p != registryv1.HandPhase_HAND_PHASE_IDLE {
		t.Fatalf("hand_release from the next call left the run %v", p)
	}
}
