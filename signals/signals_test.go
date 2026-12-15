package signals

import (
	"errors"
	"sync"
	"testing"
)

func TestSignalConnectDisconnectOrder(t *testing.T) {
	var signal Signal
	var received []string
	disconnectA := signal.Connect(func(any, map[string]any) error {
		received = append(received, "a")
		return nil
	})
	disconnectB := signal.Connect(func(any, map[string]any) error {
		received = append(received, "b")
		return errors.New("b failed")
	})
	disconnectC := signal.Connect(func(any, map[string]any) error {
		received = append(received, "c")
		return nil
	})
	if signal.ReceiverCount() != 3 {
		t.Fatalf("count = %d", signal.ReceiverCount())
	}
	// Disconnect out of order and twice; each closure must remove its own id.
	disconnectB()
	disconnectB()
	disconnectC()
	if signal.ReceiverCount() != 1 {
		t.Fatalf("count after disconnect = %d", signal.ReceiverCount())
	}
	if errs := signal.Send("sender", map[string]any{"key": "value"}); len(errs) != 0 {
		t.Fatalf("errors = %v", errs)
	}
	if len(received) != 1 || received[0] != "a" {
		t.Fatalf("received = %v", received)
	}
	disconnectA()
	if signal.ReceiverCount() != 0 {
		t.Fatalf("count after final disconnect = %d", signal.ReceiverCount())
	}
	if errs := signal.Send(nil, nil); len(errs) != 0 {
		t.Fatalf("send with no receivers = %v", errs)
	}
}

func TestSignalErrorsAndNilReceiver(t *testing.T) {
	var signal Signal
	noop := signal.Connect(nil)
	if signal.ReceiverCount() != 0 {
		t.Fatal("nil receiver was connected")
	}
	noop()

	disconnectFirst := signal.Connect(func(any, map[string]any) error { return errors.New("first") })
	defer disconnectFirst()
	disconnectSecond := signal.Connect(func(any, map[string]any) error { return errors.New("second") })
	defer disconnectSecond()
	errs := signal.Send("sender", nil)
	if len(errs) != 2 || errs[0].Error() != "first" || errs[1].Error() != "second" {
		t.Fatalf("errors = %v", errs)
	}
	if firstError(nil) != nil {
		t.Fatal("firstError(nil) is not nil")
	}
	wrapped := firstError(errs)
	if wrapped == nil || !errors.Is(wrapped, errs[0]) {
		t.Fatalf("firstError = %v", wrapped)
	}
}

func TestSignalConcurrentSendAndConnect(t *testing.T) {
	var signal Signal
	disconnect := signal.Connect(func(sender any, kwargs map[string]any) error { return nil })
	defer disconnect()
	var wait sync.WaitGroup
	for i := 0; i < 8; i++ {
		wait.Add(2)
		go func() {
			defer wait.Done()
			for j := 0; j < 50; j++ {
				if errs := signal.Send("sender", nil); len(errs) != 0 {
					t.Errorf("unexpected errors: %v", errs)
				}
			}
		}()
		go func() {
			defer wait.Done()
			for j := 0; j < 50; j++ {
				remove := signal.Connect(func(any, map[string]any) error { return nil })
				remove()
			}
		}()
	}
	wait.Wait()
	if signal.ReceiverCount() != 1 {
		t.Fatalf("final count = %d", signal.ReceiverCount())
	}
}
