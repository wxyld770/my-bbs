package cache_test

import (
	"context"
	"testing"
	"time"

	postcache "my-bbs/internal/cache"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestPostCountCache_SetGetExpireAndSeparateMetrics(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	counts := postcache.NewPostCountCache(client, postcache.PostCountConfig{
		TTL:              30 * time.Second,
		OperationTimeout: time.Second,
	})
	ctx := context.Background()

	counts.SetLikeCounts(ctx, map[uint]int64{1: 0, 2: 7})
	counts.SetCommentCounts(ctx, map[uint]int64{1: 3})

	if got := counts.GetLikeCounts(ctx, []uint{1, 2, 3, 2, 0}); !equalCounts(got, map[uint]int64{1: 0, 2: 7}) {
		t.Fatalf("like counts=%v, want cached zero and non-zero values", got)
	}
	if got := counts.GetCommentCounts(ctx, []uint{1, 2}); !equalCounts(got, map[uint]int64{1: 3}) {
		t.Fatalf("comment counts=%v, want only post 1", got)
	}

	server.FastForward(31 * time.Second)
	if got := counts.GetLikeCounts(ctx, []uint{1, 2}); len(got) != 0 {
		t.Fatalf("expired like counts=%v, want cache miss", got)
	}
	if got := counts.GetCommentCounts(ctx, []uint{1}); len(got) != 0 {
		t.Fatalf("expired comment counts=%v, want cache miss", got)
	}
}

func TestPostCountCache_CorruptValuesAndRedisFailureAreCacheMisses(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	counts := postcache.NewPostCountCache(client, postcache.PostCountConfig{OperationTimeout: 20 * time.Millisecond})
	ctx := context.Background()

	server.Set("mybbs:v1:lru:post:1:likes-count", "not-a-number")
	server.Set("mybbs:v1:lru:post:2:likes-count", "-1")
	if got := counts.GetLikeCounts(ctx, []uint{1, 2}); len(got) != 0 {
		t.Fatalf("corrupt values=%v, want cache misses", got)
	}
	if server.Exists("mybbs:v1:lru:post:1:likes-count") || server.Exists("mybbs:v1:lru:post:2:likes-count") {
		t.Fatal("corrupt cache values were not removed")
	}

	server.Close()
	if got := counts.GetLikeCounts(ctx, []uint{1}); len(got) != 0 {
		t.Fatalf("unavailable Redis counts=%v, want cache miss", got)
	}
	counts.SetLikeCounts(ctx, map[uint]int64{1: 4})
	counts.DeleteLikeCounts(ctx, 1)
	_ = client.Close()
}

func TestPostCountCache_NilClientIsDisabled(t *testing.T) {
	counts := postcache.NewPostCountCache(nil)
	ctx := context.Background()
	counts.SetLikeCounts(ctx, map[uint]int64{1: 1})
	counts.SetCommentCounts(ctx, map[uint]int64{1: 1})
	counts.DeleteLikeCounts(ctx, 1)
	counts.DeleteCommentCounts(ctx, 1)
	if got := counts.GetLikeCounts(ctx, []uint{1}); len(got) != 0 {
		t.Fatalf("disabled cache returned %v", got)
	}
}

func TestPostCountCache_DelayedBatchCannotOverwriteAnInvalidatedPost(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	counts := postcache.NewPostCountCache(client)
	ctx := context.Background()

	_, err := counts.LoadLikeCounts(ctx, []uint{1, 2, 3}, func(context.Context, []uint) (map[uint]int64, error) {
		// The first SQL read has seen 4 likes. Another request adds a like
		// and completes a fresh read before the first result reaches Redis.
		disconnected, cancel := context.WithCancel(ctx)
		cancel()
		counts.DeleteLikeCounts(disconnected, 1, 3)
		_, err := counts.LoadLikeCounts(ctx, []uint{1}, func(context.Context, []uint) (map[uint]int64, error) {
			return map[uint]int64{1: 5}, nil
		})
		return map[uint]int64{1: 4, 2: 9, 3: 2}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := counts.GetLikeCounts(ctx, []uint{1, 2, 3}); !equalCounts(got, map[uint]int64{1: 5, 2: 9}) {
		t.Fatalf("got %v, want current count 5, unaffected count 9 and a cache miss for post 3", got)
	}
}

func TestPostCountCache_OfflineBatchLoadsFromDatabase(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	counts := postcache.NewPostCountCache(client)
	got, err := counts.LoadCommentCounts(context.Background(), []uint{1, 0, 1, 2}, func(_ context.Context, ids []uint) (map[uint]int64, error) {
		if len(ids) != 2 || ids[0] != 1 || ids[1] != 2 {
			t.Fatalf("unexpected missing IDs %v", ids)
		}
		return map[uint]int64{2: 3}, nil
	})
	if err != nil || !equalCounts(got, map[uint]int64{1: 0, 2: 3}) {
		t.Fatalf("offline counts = %v, err = %v", got, err)
	}
}

func equalCounts(left, right map[uint]int64) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range right {
		if left[key] != value {
			return false
		}
	}
	return true
}
