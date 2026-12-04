package cache_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"my-bbs/internal/cache"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestDetailCacheLifetimeAndScopedInvalidation(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	c := cache.NewPostCountCache(client)
	loads := 0
	read := func(id uint, want int) {
		t.Helper()
		got, err := cache.ReadPostDetail(ctx, c, id, func(context.Context) (int, error) {
			loads++
			return loads, nil
		}, func(context.Context, int) (bool, error) { return true, nil })
		if err != nil || got != want {
			t.Fatalf("post %d: got=%d err=%v want=%d", id, got, err, want)
		}
	}
	read(1, 1)
	read(2, 2)
	server.FastForward(59 * time.Minute)
	c.InvalidatePost(ctx, 2)
	read(2, 3)
	read(1, 1)
	server.FastForward(time.Minute)
	read(1, 4)
	read(2, 3)
	c.InvalidateAuthorReads(ctx)
	read(2, 5)
}

func TestReadPostsCoalescesMissesAndIsolatesInFlightInvalidation(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	c := cache.NewPostCountCache(client)
	var loads atomic.Int32
	var group sync.WaitGroup
	for range 16 {
		group.Go(func() {
			v, err := cache.ReadPosts(ctx, c, "concurrent", func(context.Context) (int32, error) { return loads.Add(1), nil })
			if err != nil || v != 1 {
				t.Errorf("shared result = %d, %v", v, err)
			}
		})
	}
	group.Wait()
	if n := loads.Load(); n != 1 {
		t.Fatalf("got %d loads for one cold key", n)
	}
	started, resume := make(chan struct{}), make(chan struct{})
	group.Go(func() {
		_, _ = cache.ReadPosts(ctx, c, "race", func(context.Context) (int, error) {
			close(started)
			<-resume
			return 1, nil
		})
	})
	<-started
	c.InvalidatePostReads(ctx)
	read := func(want int) {
		t.Helper()
		v, err := cache.ReadPosts(ctx, c, "race", func(context.Context) (int, error) { return 2, nil })
		if err != nil || v != want {
			t.Errorf("new generation = %d, %v, want %d", v, err, want)
		}
	}
	read(2)
	close(resume)
	group.Wait()
	read(2)
}

func TestReadPostsRecoversAfterMissedInvalidation(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	c := cache.NewPostCountCache(client, cache.PostCountConfig{OperationTimeout: time.Second})
	value := 1
	read := func() {
		t.Helper()
		got, err := cache.ReadPosts(ctx, c, "page", func(context.Context) (int, error) { return value, nil })
		if err != nil || got != value {
			t.Fatalf("got %d, %v, want %d", got, err, value)
		}
	}
	read()
	server.SetError("ERR unavailable")
	value++
	c.InvalidatePostReads(ctx)
	read()
	server.SetError("")
	read()
}
