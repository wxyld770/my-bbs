import type { PostDetail } from '../types'

type Representation = { detail: PostDetail; etag: string | null }
type CachedPost = { detail: PostDetail; etag: string; expiresAt: number }
type Read = { postId: number; controller: AbortController; superseded: boolean }

const maxEntries = 20
const lifetimeMs = 60 * 60 * 1000
const entries = new Map<number, CachedPost>()
const reads = new Set<Read>()
let viewer: string | null = null

export function invalidateRecentPosts(postId?: number) {
  if (postId === undefined) entries.clear()
  else entries.delete(postId)

  for (const read of reads) {
    if (postId === undefined || read.postId === postId) read.controller.abort()
  }
}

export function resetRecentPosts() {
  invalidateRecentPosts()
  viewer = null
}

export async function readRecentPost(
  postId: number,
  token: string | null,
  load: (cached: CachedPost | undefined, signal: AbortSignal) => Promise<Representation>,
): Promise<PostDetail> {
  if (viewer !== token) {
    invalidateRecentPosts()
    viewer = token
  }
  const now = Date.now()
  for (const [id, entry] of entries) {
    if (entry.expiresAt <= now) entries.delete(id)
  }

  const read = { postId, controller: new AbortController(), superseded: false }
  reads.add(read)
  try {
    const { detail, etag } = await load(entries.get(postId), read.controller.signal)
    read.controller.signal.throwIfAborted()
    if (read.superseded) return detail
    // A slower preceding request may finish its own read, but cannot overwrite this entry.
    for (const previous of reads) {
      if (previous === read) break
      if (previous.postId === postId) previous.superseded = true
    }
    entries.delete(postId)
    if (etag) {
      entries.set(postId, { detail, etag, expiresAt: Date.now() + lifetimeMs })
      if (entries.size > maxEntries) {
        const oldest = entries.keys().next()
        if (!oldest.done) entries.delete(oldest.value)
      }
    }
    return detail
  } catch (error) {
    if (!read.controller.signal.aborted && !read.superseded) invalidateRecentPosts(postId)
    throw error
  } finally {
    reads.delete(read)
  }
}
