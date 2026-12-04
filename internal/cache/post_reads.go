package cache

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

const postReadPrefix = "mybbs:v1:lru:post-read:"
const PostDetailTTL = time.Hour

// A random generation cannot revive older keys when Redis evicts this key.
var readGeneration = redis.NewScript(`
local generation = redis.call('GET', KEYS[1])
if not generation then
  generation = ARGV[1]
  redis.call('SET', KEYS[1], generation)
end
if not KEYS[2] then return generation end
local scope = redis.call('GET', KEYS[2])
if not scope then
  scope = ARGV[2]
  redis.call('SET', KEYS[2], scope, 'PX', ARGV[3])
end
return generation .. ':' .. scope`)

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

func (c *PostCountCache) InvalidateAuthorReads(ctx context.Context) {
	if c != nil && c.redis != nil {
		c.authors.invalidate(ctx, c)
		c.details.invalidate(ctx, c)
		c.InvalidatePostReads(ctx)
	}
}

func (c *PostCountCache) InvalidatePost(ctx context.Context, id uint) {
	if c != nil && c.redis != nil {
		c.invalidateScope(ctx, &c.details, id)
		c.InvalidatePostReads(ctx)
	}
}

func (c *PostCountCache) InvalidateComments(ctx context.Context, postID uint) {
	if c != nil && c.redis != nil {
		c.invalidateScope(ctx, &c.comments, postID)
	}
}

func (c *PostCountCache) invalidateScope(ctx context.Context, ns *readNamespace, id uint) {
	op, cancel := c.withTimeout(context.WithoutCancel(ctx))
	err := c.redis.Del(op, ns.scopeKey(id)).Err()
	cancel()
	if err != nil {
		// The namespace remembers a failed write and retries before serving hits.
		ns.invalidate(ctx, c)
	}
}

func (ns *readNamespace) scopeKey(id uint) string {
	return ns.key + ":" + strconv.FormatUint(uint64(id), 10)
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
	return readPosts(ctx, c, &c.posts, "", key, c.ttl, load, validate...)
}

func ReadHotPosts[T any](ctx context.Context, c *PostCountCache, key string, load func(context.Context) (T, error), validate ...func(context.Context, T) (bool, error)) (T, error) {
	if c == nil || c.redis == nil {
		return load(ctx)
	}
	return readPosts(ctx, c, &c.hotPosts, "", key, c.ttl, load, validate...)
}

// ReadAuthors caches public profile fields independently of forum activity.
func ReadAuthors[T any](ctx context.Context, c *PostCountCache, key string, load func(context.Context) (T, error)) (T, error) {
	if c == nil || c.redis == nil {
		return load(ctx)
	}
	return readPosts(ctx, c, &c.authors, "", key, c.ttl, load)
}

func ReadPostDetail[T any](ctx context.Context, c *PostCountCache, id uint, load func(context.Context) (T, error), validate func(context.Context, T) (bool, error)) (T, error) {
	if c == nil || c.redis == nil {
		return load(ctx)
	}
	return readPosts(ctx, c, &c.details, c.details.scopeKey(id), "detail", PostDetailTTL, load, validate)
}

func ReadComments[T any](ctx context.Context, c *PostCountCache, postID uint, key string, load func(context.Context) (T, error), validate func(context.Context, T) (bool, error)) (T, error) {
	if c == nil || c.redis == nil {
		return load(ctx)
	}
	return readPosts(ctx, c, &c.comments, c.comments.scopeKey(postID), key, c.ttl, load, validate)
}

func readPosts[T any](ctx context.Context, c *PostCountCache, ns *readNamespace, scope, key string, ttl time.Duration, load func(context.Context) (T, error), validate ...func(context.Context, T) (bool, error)) (T, error) {
	// Retry a write that Redis missed during an outage. Every attempt uses a
	// fresh generation so a delayed retry cannot resurrect cached data.
	if revision := ns.writes.Load(); revision != ns.published.Load() && !ns.publish(ctx, c, revision) {
		return load(ctx)
	}
	op, cancel := c.withTimeout(ctx)
	keys := []string{ns.key}
	args := []any{rand.Text()}
	if scope != "" {
		keys = append(keys, scope)
		args = append(args, rand.Text(), max(ttl.Milliseconds(), 1))
	}
	generation, err := readGeneration.Run(op, c.redis, keys, args...).Text()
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
		_ = c.redis.Set(op, key, call.data, ttl).Err()
		cancel()
	}
	return value, nil
}
