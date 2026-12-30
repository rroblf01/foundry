package redis

import (
	"context"
	"testing"
	"time"
)

func TestPoolDiscardsConnectionsClosedByServer(t *testing.T) {
	server := startFakeRedis(t, "")
	client, err := NewClient(Options{Addr: server.listener.Addr().String(), PoolSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	if err := client.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	// A rested connection that is still open is reused.
	connection := <-client.idle
	connection.lastUsed = time.Now().Add(-time.Minute)
	client.idle <- connection
	if err := client.Ping(ctx); err != nil || client.dialCount.Load() != 1 {
		t.Fatalf("Ping = %v after %d dials", err, client.dialCount.Load())
	}
	// A closed one is replaced without failing the command.
	connection = <-client.idle
	connection.lastUsed = time.Now().Add(-time.Minute)
	_ = connection.nc.Close()
	client.idle <- connection
	if err := client.Ping(ctx); err != nil || client.dialCount.Load() != 2 {
		t.Fatalf("Ping = %v after %d dials", err, client.dialCount.Load())
	}
}

func TestLockUnlockCanBeRetried(t *testing.T) {
	server := startFakeRedis(t, "")
	client, err := NewClient(Options{Addr: server.listener.Addr().String()})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	lock, ok, err := client.TryLock(context.Background(), "retry", time.Minute)
	if err != nil || !ok {
		t.Fatalf("TryLock = %v, %v", ok, err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	// Fill the pool so the cancelled context is what makes the command fail.
	held := make([]*redisConn, 0, cap(client.slots))
	for range cap(client.slots) {
		connection, err := client.acquire(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, connection)
	}
	if _, err := lock.Unlock(cancelled); err == nil {
		t.Fatal("Unlock succeeded without a connection")
	}
	for _, connection := range held {
		client.release(connection)
	}
	released, err := lock.Unlock(context.Background())
	if err != nil || !released {
		t.Fatalf("retried Unlock = %v, %v", released, err)
	}
}
