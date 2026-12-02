package cache

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"sync/atomic"

	"github.com/redis/go-redis/v9"
)

const postReadPrefix = "mybbs:v1:lru:post-read:"

// A random generation cannot revive older keys when Redis evicts this key.
var readGeneration = redis.NewScript(`
local generation = redis.call('GET', KEYS[1])
if generation then return generation end
redis.call('SET', KEYS[1], ARGV[1])
return ARGV[1]`)

type postReadCall struct {
	done chan struct{}
	data []byte
	err  error
}

type readNamespace struct {
	key       string
	writes    atomic.Uint64
	published atomic.Uint64
}

// InvalidatePostReads switches all readers to a new namespace. A read that
// started before the write can only populate its old namespace.
func (c *PostCountCache) InvalidatePostReads(ctx context.Context) {
	if c == nil || c.redis == nil {
		return
	}
	c.posts.invalidate(ctx, c)
	c.InvalidateHotPosts(ctx)
}

func (c *PostCountCache) InvalidateHotPosts(ctx context.Context) {
	if c != nil && c.redis != nil {
		c.hotPosts.invalidate(ctx, c)
	}
}

func (ns *readNamespace) invalidate(ctx context.Context, c *PostCountCache) {
	ns.publish(context.WithoutCancel(ctx), c, ns.writes.Add(1))
}

func (ns *readNamespace) publish(ctx context.Context, c *PostCountCache, revision uint64) bool {
	op, cancel := c.withTimeout(ctx)
	defer cancel()
	if c.redis.Set(op, ns.key, rand.Text(), 0).Err() != nil {
		return false
	}
	ns.published.Store(revision)
	return true
}

// ReadPosts caches successful reads and coalesces simultaneous loads of a key.
// A validator checks authoritative visibility before a cached public result
// can leave the service, including after an unsuccessful Redis invalidation.
func ReadPosts[T any](ctx context.Context, c *PostCountCache, key string, load func(context.Context) (T, error), validate ...func(context.Context, T) (bool, error)) (T, error) {
	if c == nil || c.redis == nil {
		return load(ctx)
	}
	return readPosts(ctx, c, &c.posts, key, load, validate...)
}

func ReadHotPosts[T any](ctx context.Context, c *PostCountCache, key string, load func(context.Context) (T, error), validate ...func(context.Context, T) (bool, error)) (T, error) {
	if c == nil || c.redis == nil {
		return load(ctx)
	}
	return readPosts(ctx, c, &c.hotPosts, key, load, validate...)
}

func readPosts[T any](ctx context.Context, c *PostCountCache, ns *readNamespace, key string, load func(context.Context) (T, error), validate ...func(context.Context, T) (bool, error)) (T, error) {
	// Retry a write that Redis missed during an outage. Every attempt uses a
	// fresh generation so a delayed retry cannot resurrect cached data.
	if revision := ns.writes.Load(); revision != ns.published.Load() && !ns.publish(ctx, c, revision) {
		return load(ctx)
	}
	op, cancel := c.withTimeout(ctx)
	generation, err := readGeneration.Run(op, c.redis, []string{ns.key}, rand.Text()).Text()
	cancel()
	if err != nil {
		return load(ctx)
	}
	key = postReadPrefix + generation + ":" + key
	call := &postReadCall{done: make(chan struct{})}
	existing, joined := c.postReads.LoadOrStore(key, call)
	var value T
	if joined {
		other := existing.(*postReadCall)
		select {
		case <-ctx.Done():
			return value, ctx.Err()
		case <-other.done:
			if other.err != nil {
				if errors.Is(other.err, context.Canceled) || errors.Is(other.err, context.DeadlineExceeded) {
					return load(ctx)
				}
				return value, other.err
			}
			if json.Unmarshal(other.data, &value) == nil {
				return value, nil
			}
			return load(ctx)
		}
	}
	defer func() {
		c.postReads.Delete(key)
		close(call.done)
	}()
	op, cancel = c.withTimeout(ctx)
	data, err := c.redis.Get(op, key).Bytes()
	cancel()
	if err == nil && json.Unmarshal(data, &value) == nil {
		valid := true
		if len(validate) > 0 {
			valid, call.err = validate[0](ctx, value)
		}
		if call.err != nil {
			var zero T
			return zero, call.err
		}
		if valid {
			call.data = data
			return value, nil
		}
	}
	value, call.err = load(ctx)
	if call.err != nil {
		return value, call.err
	}
	call.data, err = json.Marshal(value)
	if err == nil {
		op, cancel = c.withTimeout(ctx)
		_ = c.redis.Set(op, key, call.data, c.ttl).Err()
		cancel()
	}
	return value, nil
}
