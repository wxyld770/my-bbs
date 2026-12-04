// Package cache contains disposable cache-aside adapters. Cached values must
// never be the source of truth and every read path must be able to fall back to
// the database.
package cache

import (
	"context"
	"crypto/rand"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	DefaultPostCountTTL          = 30 * time.Second
	DefaultRedisOperationTimeout = 100 * time.Millisecond

	postCountKeyPrefix = "mybbs:v1:lru:post:"
)

type postCountMetric string

const (
	likeCountMetric    postCountMetric = "likes"
	commentCountMetric postCountMetric = "comments"
)

// PostCountConfig bounds cache staleness and the time a failed cache may add
// to a request. Non-positive values use the package defaults.
type PostCountConfig struct {
	TTL              time.Duration
	OperationTimeout time.Duration
}

// PostCountCache stores disposable counters and shared reads in the LRU Redis.
// A nil client disables caching. Viewer-specific decisions stay in the service.
type PostCountCache struct {
	redis            redis.Cmdable
	ttl              time.Duration
	operationTimeout time.Duration
	postReads        sync.Map
	posts            readNamespace
	hotPosts         readNamespace
	details          readNamespace
	comments         readNamespace
	authors          readNamespace
}

func NewPostCountCache(commands redis.Cmdable, configs ...PostCountConfig) *PostCountCache {
	config := PostCountConfig{
		TTL:              DefaultPostCountTTL,
		OperationTimeout: DefaultRedisOperationTimeout,
	}
	if len(configs) > 0 {
		if configs[0].TTL > 0 {
			config.TTL = configs[0].TTL
		}
		if configs[0].OperationTimeout > 0 {
			config.OperationTimeout = configs[0].OperationTimeout
		}
	}
	return &PostCountCache{
		redis:            commands,
		ttl:              config.TTL,
		operationTimeout: config.OperationTimeout,
		posts:            readNamespace{key: postReadPrefix + "generation"},
		hotPosts:         readNamespace{key: postReadPrefix + "hot-generation"},
		details:          readNamespace{key: postReadPrefix + "detail-generation"},
		comments:         readNamespace{key: postReadPrefix + "comment-generation"},
		authors:          readNamespace{key: postReadPrefix + "author-generation"},
	}
}

func (c *PostCountCache) GetLikeCounts(ctx context.Context, postIDs []uint) map[uint]int64 {
	hits, _ := c.getMany(ctx, likeCountMetric, uniqueNonZeroIDs(postIDs), "")
	return hits
}

func (c *PostCountCache) GetCommentCounts(ctx context.Context, postIDs []uint) map[uint]int64 {
	hits, _ := c.getMany(ctx, commentCountMetric, uniqueNonZeroIDs(postIDs), "")
	return hits
}

type countLoader func(context.Context, []uint) (map[uint]int64, error)

func (c *PostCountCache) LoadLikeCounts(ctx context.Context, ids []uint, load countLoader) (map[uint]int64, error) {
	return c.loadCounts(ctx, likeCountMetric, ids, load)
}

func (c *PostCountCache) LoadCommentCounts(ctx context.Context, ids []uint, load countLoader) (map[uint]int64, error) {
	return c.loadCounts(ctx, commentCountMetric, ids, load)
}

func (c *PostCountCache) SetLikeCounts(ctx context.Context, counts map[uint]int64) {
	c.setMany(ctx, likeCountMetric, counts)
}

func (c *PostCountCache) SetCommentCounts(ctx context.Context, counts map[uint]int64) {
	c.setMany(ctx, commentCountMetric, counts)
}

func (c *PostCountCache) DeleteLikeCounts(ctx context.Context, postIDs ...uint) {
	c.delete(ctx, likeCountMetric, postIDs)
}

func (c *PostCountCache) DeleteCommentCounts(ctx context.Context, postIDs ...uint) {
	c.delete(ctx, commentCountMetric, postIDs)
}

// An empty token is a read-only lookup. Otherwise mark each missing counter
// before querying SQL, so DEL after a mutation also invalidates its pending fill.
var readCountSlots = redis.NewScript(`
local values = redis.call('MGET', unpack(KEYS))
for i, value in ipairs(values) do
    if not value or (not string.match(value, '^%d+$') and string.sub(value, 1, 1) ~= '~') then
        if ARGV[1] ~= '' then
            redis.call('SET', KEYS[i], ARGV[1], 'PX', ARGV[2])
            values[i] = ARGV[1]
        elseif value then
            redis.call('DEL', KEYS[i])
            values[i] = false
        end
    end
end
return values`)

var fillCountSlots = redis.NewScript(`
for i, key in ipairs(KEYS) do
    if redis.call('GET', key) == ARGV[2 * i] then
        redis.call('SET', key, ARGV[2 * i + 1], 'PX', ARGV[1])
    end
end
return 1`)

func (c *PostCountCache) getMany(ctx context.Context, metric postCountMetric, ids []uint, token string) (map[uint]int64, map[uint]string) {
	hits := make(map[uint]int64)
	if c == nil || c.redis == nil || len(ids) == 0 {
		return hits, nil
	}
	keys := make([]string, len(ids))
	for i, postID := range ids {
		keys[i] = postCountKey(metric, postID)
	}

	opCtx, cancel := c.withTimeout(ctx)
	defer cancel()
	values, err := readCountSlots.Run(opCtx, c.redis, keys, token, max(1, c.ttl.Milliseconds())).Slice()
	if err != nil {
		return hits, nil
	}

	slots := make(map[uint]string)
	for i, raw := range values {
		value, ok := raw.(string)
		if !ok {
			continue
		}
		if strings.HasPrefix(value, "~") {
			slots[ids[i]] = value
			continue
		}
		count, err := strconv.ParseInt(value, 10, 64)
		if err != nil || count < 0 {
			continue
		}
		hits[ids[i]] = count
	}
	return hits, slots
}

func (c *PostCountCache) loadCounts(ctx context.Context, metric postCountMetric, ids []uint, load countLoader) (map[uint]int64, error) {
	ids = uniqueNonZeroIDs(ids)
	token := "~" + rand.Text()
	counts, slots := c.getMany(ctx, metric, ids, token)
	missing := make([]uint, 0, len(ids))
	for _, id := range ids {
		if _, ok := counts[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return counts, nil
	}
	loaded, err := load(ctx, missing)
	if err != nil {
		return nil, err
	}
	for _, id := range missing {
		counts[id] = loaded[id]
	}
	if len(slots) > 0 {
		keys := make([]string, 0, len(slots))
		args := []any{max(1, c.ttl.Milliseconds())}
		for id, slot := range slots {
			keys = append(keys, postCountKey(metric, id))
			args = append(args, slot, counts[id])
		}
		op, cancel := c.withTimeout(ctx)
		defer cancel()
		_ = fillCountSlots.Run(op, c.redis, keys, args...).Err()
	}
	return counts, nil
}

func (c *PostCountCache) setMany(ctx context.Context, metric postCountMetric, counts map[uint]int64) {
	if c == nil || c.redis == nil || len(counts) == 0 {
		return
	}
	opCtx, cancel := c.withTimeout(ctx)
	defer cancel()
	_, _ = c.redis.Pipelined(opCtx, func(pipe redis.Pipeliner) error {
		for postID, count := range counts {
			if postID == 0 || count < 0 {
				continue
			}
			pipe.Set(opCtx, postCountKey(metric, postID), strconv.FormatInt(count, 10), c.ttl)
		}
		return nil
	})
}

func (c *PostCountCache) delete(ctx context.Context, metric postCountMetric, postIDs []uint) {
	if c == nil || c.redis == nil || len(postIDs) == 0 {
		return
	}
	ids := uniqueNonZeroIDs(postIDs)
	keys := make([]string, len(ids))
	for i, postID := range ids {
		keys[i] = postCountKey(metric, postID)
	}
	if len(keys) == 0 {
		return
	}
	// The SQL write has already committed, even if its client disconnected.
	if ctx != nil {
		ctx = context.WithoutCancel(ctx)
	}
	opCtx, cancel := c.withTimeout(ctx)
	defer cancel()
	_ = c.redis.Del(opCtx, keys...).Err()
}

func (c *PostCountCache) withTimeout(parent context.Context) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(parent, c.operationTimeout)
}

func postCountKey(metric postCountMetric, postID uint) string {
	return postCountKeyPrefix + strconv.FormatUint(uint64(postID), 10) + ":" + string(metric) + "-count"
}

func uniqueNonZeroIDs(ids []uint) []uint {
	seen := make(map[uint]struct{}, len(ids))
	result := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}
