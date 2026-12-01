package daemon

import (
	"context"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/borismilner/rig/client"
	rigv1 "github.com/borismilner/rig/proto/rig/v1"
)

// TestAHelloWhoseConnectionWentLeavesTheNameFree is the leak deskscan met on
// 2026-12-01. A restarted child said hello while the old child still held
// the name, so its hello waited in awaitRelease; it was then stopped before
// the wait ended. Its connection closed with nothing registered to forget,
// and the waiting hello registered afterwards for a dead session. Every later
// child was refused as a duplicate of that dead pid until rigd restarted.
func TestAHelloWhoseConnectionWentLeavesTheNameFree(t *testing.T) {
	sock, _ := upDaemon(t, nil)
	dial := func() *client.Client {
		c, err := client.Dial(sock)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		c.Handle(func(method string, _ []byte) (proto.Message, error) {
			return &rigv1.CallResponse{Result: []byte(`{}`)}, nil
		})
		return c
	}
	hello := func(c *client.Client, d time.Duration) error {
		ctx, cancel := context.WithTimeout(context.Background(), d)
		defer cancel()
		_, err := c.Hello(ctx, testDeclaration("shelf"))
		return err
	}

	old := dial()
	if err := hello(old, 5*time.Second); err != nil {
		t.Fatalf("the old child could not register: %v", err)
	}

	// The new child's hello waits on the old one, and the new child is
	// stopped mid-wait.
	gone := dial()
	waiting := make(chan struct{})
	go func() {
		defer close(waiting)
		_ = hello(gone, 300*time.Millisecond)
	}()
	time.Sleep(100 * time.Millisecond)
	_ = gone.Close()
	<-waiting

	// The old child goes, which ends the wait of a hello whose connection
	// is already closed.
	_ = old.Close()
	time.Sleep(releaseWait / 2)

	last := dial()
	defer func() { _ = last.Close() }()
	if err := hello(last, 5*time.Second); err != nil {
		t.Fatalf("the next child was refused, so a closed connection still "+
			"holds the name: %v", err)
	}
}
