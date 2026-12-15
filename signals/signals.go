// Package signals implements Django-style signals: named notifications that
// decouple model lifecycle hooks from the ORM.
package signals

import (
	"fmt"
	"sync"
)

// Receiver handles a signal. Returning an error aborts the operation that sent
// the signal.
type Receiver func(sender any, kwargs map[string]any) error

type receiverEntry struct {
	id uint64
	fn Receiver
}

// Signal is a set of connected receivers.
type Signal struct {
	mu        sync.RWMutex
	nextID    uint64
	receivers []receiverEntry
}

// Connect adds a receiver and returns an idempotent function that disconnects
// it. Disconnect functions remain safe to call in any order.
func (s *Signal) Connect(receiver Receiver) func() {
	if receiver == nil {
		return func() {}
	}
	s.mu.Lock()
	s.nextID++
	id := s.nextID
	s.receivers = append(s.receivers, receiverEntry{id: id, fn: receiver})
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			for index, entry := range s.receivers {
				if entry.id == id {
					s.receivers = append(s.receivers[:index], s.receivers[index+1:]...)
					return
				}
			}
		})
	}
}

// Send notifies every receiver and returns their errors.
func (s *Signal) Send(sender any, kwargs map[string]any) []error {
	s.mu.RLock()
	receivers := make([]Receiver, len(s.receivers))
	for i, entry := range s.receivers {
		receivers[i] = entry.fn
	}
	s.mu.RUnlock()
	var errs []error
	for _, receiver := range receivers {
		if err := receiver(sender, kwargs); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// ReceiverCount reports how many receivers are connected.
func (s *Signal) ReceiverCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.receivers)
}

// The model lifecycle signals.
var (
	// PreSave is sent before a model is inserted or updated.
	PreSave Signal

	// PostSave is sent after a model is saved. kwargs["created"] is a bool.
	PostSave Signal

	// PreDelete is sent before a model is deleted.
	PreDelete Signal

	// PostDelete is sent after a model is deleted.
	PostDelete Signal

	// M2MChanged is sent when a many-to-many relation changes.
	M2MChanged Signal
)

func firstError(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("signals: receiver failed: %w", errs[0])
}
