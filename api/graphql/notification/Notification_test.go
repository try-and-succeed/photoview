package notification

import (
	"testing"
	"time"

	"github.com/photoview/photoview/api/graphql/models"
)

// A client whose connection has stalled stops reading its channel. Before the
// fix, the broadcast blocked on it while holding notificationLock, which
// stalled the scanner queue and every later RegisterListener and
// DeregisterListener.
func TestBroadcastDoesNotWaitForAListenerThatStoppedReading(t *testing.T) {
	user := models.User{Username: "test"}

	stalled := make(chan *models.Notification, 1)
	stalledID := RegisterListener(&user, stalled)
	healthy := make(chan *models.Notification, ListenerBufferSize)
	healthyID := RegisterListener(&user, healthy)
	t.Cleanup(func() {
		_ = DeregisterListener(stalledID)
		_ = DeregisterListener(healthyID)
	})

	stalled <- &models.Notification{Key: "fills-the-buffer"}

	done := make(chan struct{})
	go func() {
		BroadcastNotification(&models.Notification{Key: "first"})
		BroadcastNotification(&models.Notification{Key: "second"})
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		// Unblock the stuck broadcast, or the cleanup would wait for the
		// lock it holds and the test would hang instead of failing.
		go func() {
			for range stalled {
			}
		}()
		t.Fatal("BroadcastNotification blocked on a listener that does not read its channel")
	}

	for _, want := range []string{"first", "second"} {
		select {
		case got := <-healthy:
			if got.Key != want {
				t.Errorf("healthy listener got %q, want %q", got.Key, want)
			}
		default:
			t.Errorf("healthy listener did not get %q", want)
		}
	}

	if got := <-stalled; got.Key != "fills-the-buffer" {
		t.Errorf("stalled listener's buffered notification = %q, want the one it already held", got.Key)
	}

	// The lock must be free again for subscriptions coming and going.
	registered := make(chan struct{})
	go func() {
		id := RegisterListener(&user, make(chan *models.Notification, 1))
		_ = DeregisterListener(id)
		close(registered)
	}()

	select {
	case <-registered:
	case <-time.After(5 * time.Second):
		t.Fatal("RegisterListener/DeregisterListener blocked after a broadcast")
	}
}
