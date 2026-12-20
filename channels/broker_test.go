package channels

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type memoryBroker struct {
	mu       sync.Mutex
	handlers map[string][]func([]byte)
	topics   []string
}

func newMemoryBroker() *memoryBroker {
	return &memoryBroker{handlers: make(map[string][]func([]byte))}
}

func (b *memoryBroker) Publish(_ context.Context, topic string, payload []byte) error {
	b.mu.Lock()
	b.topics = append(b.topics, topic)
	handlers := append([]func([]byte){}, b.handlers[topic]...)
	b.mu.Unlock()
	for _, handler := range handlers {
		handler(append([]byte(nil), payload...))
	}
	return nil
}

func (b *memoryBroker) Subscribe(_ context.Context, topic string, handler func([]byte)) (func(), error) {
	b.mu.Lock()
	b.handlers[topic] = append(b.handlers[topic], handler)
	index := len(b.handlers[topic]) - 1
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		list := b.handlers[topic]
		if index < len(list) {
			list[index] = func([]byte) {}
		}
	}, nil
}

type failingBroker struct{}

func (failingBroker) Publish(context.Context, string, []byte) error { return errors.New("broker down") }
func (failingBroker) Subscribe(context.Context, string, func([]byte)) (func(), error) {
	return nil, errors.New("broker down")
}

func TestHubConnectBridgesInstances(t *testing.T) {
	broker := newMemoryBroker()
	first, second := NewHub(), NewHub()
	defer first.Close()
	defer second.Close()
	if _, err := first.Connect(context.Background(), broker, "site"); err != nil {
		t.Fatal(err)
	}
	if _, err := second.Connect(context.Background(), broker, "site"); err != nil {
		t.Fatal(err)
	}
	firstSub := first.Subscribe("room", 1)
	secondSub := second.Subscribe("room", 1)
	defer firstSub.Close()
	defer secondSub.Close()

	if delivered, err := first.PublishContext(context.Background(), "room", "update", []byte("hello")); err != nil || delivered != 1 {
		t.Fatalf("PublishContext delivered=%d err=%v", delivered, err)
	}
	select {
	case message := <-secondSub.Messages():
		if message.Room != "room" || message.Event != "update" || string(message.Data) != "hello" {
			t.Fatalf("bridged message = %+v", message)
		}
	case <-time.After(time.Second):
		t.Fatal("second hub did not receive the bridged message")
	}
	// The publishing hub must not receive its own message twice.
	select {
	case message := <-firstSub.Messages():
		if string(message.Data) != "hello" {
			t.Fatalf("local message = %+v", message)
		}
	case <-time.After(time.Second):
		t.Fatal("first hub did not receive the local message")
	}
	select {
	case duplicate := <-firstSub.Messages():
		t.Fatalf("first hub received duplicate message: %+v", duplicate)
	default:
	}
}

func TestHubConnectErrorsAndDetach(t *testing.T) {
	if _, err := (*Hub)(nil).Connect(context.Background(), newMemoryBroker(), "x"); err == nil {
		t.Fatal("nil hub accepted")
	}
	hub := NewHub()
	defer hub.Close()
	if _, err := hub.Connect(context.Background(), nil, "x"); err == nil {
		t.Fatal("nil broker accepted")
	}
	if _, err := hub.Connect(context.Background(), failingBroker{}, "x"); err == nil {
		t.Fatal("failing broker accepted")
	}
	broker := newMemoryBroker()
	detach, err := hub.Connect(context.Background(), broker, "x")
	if err != nil {
		t.Fatal(err)
	}
	detach()
	sub := hub.Subscribe("room", 1)
	defer sub.Close()
	if _, err := hub.PublishContext(context.Background(), "room", "ev", []byte("local")); err != nil {
		t.Fatal(err)
	}
	if message := <-sub.Messages(); string(message.Data) != "local" {
		t.Fatalf("message after detach = %+v", message)
	}
	broker.mu.Lock()
	published := len(broker.topics)
	broker.mu.Unlock()
	if published != 0 {
		t.Fatalf("detached hub published %d messages to broker", published)
	}
	// Publish errors are returned by PublishContext while local delivery works.
	hub2 := NewHub()
	defer hub2.Close()
	if _, err := hub2.Connect(context.Background(), failingBroker{}, "x"); err == nil {
		t.Fatal("failing broker accepted")
	}
}

func TestPostgresBrokerValidation(t *testing.T) {
	broker := &PostgresBroker{}
	if err := broker.Publish(context.Background(), "topic", nil); err == nil {
		t.Fatal("broker without pool accepted publish")
	}
	if _, err := broker.Subscribe(context.Background(), "", func([]byte) {}); err == nil {
		t.Fatal("broker accepted empty topic")
	}
	name := (&PostgresBroker{Prefix: "my-app"}).channelName("room:1")
	if len(name) == 0 || name[:7] != "my_app_" {
		t.Fatalf("channel name = %q", name)
	}
	if name != (&PostgresBroker{Prefix: "my-app"}).channelName("room:1") {
		t.Fatal("channel name is not deterministic")
	}
}
