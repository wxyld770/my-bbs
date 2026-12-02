import { api } from './api'
import { getErrorMessage } from './errors'
import type { HotPostItem, PostListItem } from '../types'

const PAGE_SIZE = 10
export const HOME_FEED_TTL_MS = 5 * 60_000
type PostCounts = Partial<Pick<PostListItem, 'like_count' | 'comment_count'>>

interface HomeFeedSnapshot {
  posts: PostListItem[]
  pageNo: number
  hasMore: boolean
  loading: boolean
  loadingMore: boolean
  error: string
  loadMoreError: string
  hotPosts: HotPostItem[]
  hotLoading: boolean
  hotError: string
}

// One instance belongs to a single browsing session and content revision.
// Requests can finish while a post is open, or be shared by a remounted page.
export class HomeFeed {
  readonly createdAt = Date.now()
  scrollY = 0
  private listeners = new Set<() => void>()
  private loadingPage = false
  private loadingRanking = false
  private rankingReady = false
  // Keep completed writes and known removals ahead of older page or ranking responses.
  private postChanges = new Map<number, PostCounts | null>()
  private snapshot: HomeFeedSnapshot = {
    posts: [], pageNo: 0, hasMore: false, loading: true, loadingMore: false,
    error: '', loadMoreError: '', hotPosts: [], hotLoading: true, hotError: '',
  }

  read = () => this.snapshot
  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => { this.listeners.delete(listener) }
  }

  private update(changes: Partial<HomeFeedSnapshot>) {
    this.snapshot = { ...this.snapshot, ...changes }
    this.listeners.forEach((listener) => listener())
  }

  private applyChanges<T extends PostListItem>(posts: T[]): T[] {
    return posts.flatMap((post) => {
      const change = this.postChanges.get(post.id)
      if (change === null) return []
      return [change ? { ...post, ...change } : post]
    })
  }

  patchPost(id: number, counts: PostCounts | null) {
    const current = this.postChanges.get(id)
    if (current === null) return
    this.postChanges.set(id, counts ? { ...current, ...counts } : null)
    this.update({
      posts: this.applyChanges(this.snapshot.posts),
      hotPosts: this.applyChanges(this.snapshot.hotPosts),
    })
  }

  enter() {
    if (!this.snapshot.pageNo) void this.loadPage()
    if (!this.rankingReady) void this.loadRanking()
  }

  loadPage = async () => {
    const { pageNo, hasMore } = this.snapshot
    if (this.loadingPage || (pageNo > 0 && !hasMore)) return
    this.loadingPage = true
    this.update({ loading: pageNo === 0, loadingMore: pageNo > 0, error: '', loadMoreError: '' })
    try {
      const nextPage = pageNo + 1
      const page = await api.listPosts({ pageNo: nextPage, pageSize: PAGE_SIZE })
      const { posts } = this.snapshot
      const known = new Set(posts.map((post) => post.id))
      this.update({
        posts: [...posts, ...this.applyChanges(page.list.filter((post) => !known.has(post.id)))],
        pageNo: nextPage,
        hasMore: page.hasMore && page.list.length > 0,
      })
    } catch (error) {
      this.update(pageNo === 0 ? { error: getErrorMessage(error) } : { loadMoreError: getErrorMessage(error) })
    } finally {
      this.loadingPage = false
      this.update({ loading: false, loadingMore: false })
    }
  }

  loadRanking = async () => {
    if (this.loadingRanking) return
    this.loadingRanking = true
    this.update({ hotLoading: true, hotError: '' })
    try {
      const ranking = await api.listHotPosts()
      this.rankingReady = true
      this.update({ hotPosts: this.applyChanges(ranking.list) })
    } catch (error) {
      this.update({ hotError: getErrorMessage(error) })
    } finally {
      this.loadingRanking = false
      this.update({ hotLoading: false })
    }
  }
}

export function createHomeFeedCache() {
  let feed: HomeFeed | undefined
  let lastHomeKey: string | undefined
  const getHomeFeed = (key: string, returnKey?: string) => {
    const resuming = lastHomeKey !== undefined && (lastHomeKey === key || lastHomeKey === returnKey)
    if (!feed || (!resuming && Date.now() - feed.createdAt >= HOME_FEED_TTL_MS)) feed = new HomeFeed()
    if (!resuming) feed.scrollY = 0
    lastHomeKey = key
    return feed
  }
  return { getHomeFeed, patchHomePost: (id: number, counts: PostCounts | null) => feed?.patchPost(id, counts) }
}
