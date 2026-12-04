import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '../src/lib/api'
import { resetRecentPosts } from '../src/lib/recentPosts'

function ok(data: unknown, etag?: string): Response {
  return Response.json({ code: 0, message: 'ok', data }, { headers: etag ? { ETag: etag } : {} })
}

function unchanged(etag: string): Response {
  return new Response(null, { status: 304, headers: { ETag: etag } })
}

function denied(): Response {
  return Response.json({ code: 40402, message: '帖子不存在' }, { status: 404 })
}

function setupFetch() {
  const fetchMock = vi.fn<typeof fetch>()
  vi.stubGlobal('fetch', fetchMock)
  return {
    fetchMock,
    lastHeader(name: string) {
      return new Headers(fetchMock.mock.lastCall?.[1]?.headers).get(name)
    },
  }
}

describe('recent post revalidation', () => {
  beforeEach(resetRecentPosts)

  it('reuses a body only after a matching 304, and replaces it on a changed 200', async () => {
    const { fetchMock, lastHeader } = setupFetch()
    fetchMock.mockResolvedValueOnce(ok({ post: { title: 'first' } }, '"v1"'))
    const first = await api.getPost(7, 'alice')
    expect(lastHeader('If-None-Match')).toBeNull()

    fetchMock.mockResolvedValueOnce(unchanged('"v1"'))
    expect(await api.getPost(7, 'alice')).toBe(first)
    expect(lastHeader('If-None-Match')).toBe('"v1"')
    expect(lastHeader('Authorization')).toBe('Bearer alice')
    expect(fetchMock.mock.lastCall?.[1]?.cache).toBe('no-store')

    fetchMock.mockResolvedValueOnce(ok({ post: { title: 'updated' } }, '"v2"'))
    const fresh = await api.getPost(7, 'alice')
    expect(fresh.post.title).toBe('updated')
    fetchMock.mockResolvedValueOnce(unchanged('"v2"'))
    expect(await api.getPost(7, 'alice')).toBe(fresh)
    expect(lastHeader('If-None-Match')).toBe('"v2"')
  })

  it.each([undefined, 'W/"v1"'])('accepts an authorized 304 with ETag %s', async (etag) => {
    const { fetchMock, lastHeader } = setupFetch()
    fetchMock.mockResolvedValueOnce(ok({ post: { title: 'first' } }, '"v1"'))
    const first = await api.getPost(7)
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 304, headers: etag ? { ETag: etag } : {} }))
    expect(await api.getPost(7)).toBe(first)
    fetchMock.mockResolvedValueOnce(unchanged('"v1"'))
    expect(await api.getPost(7)).toBe(first)
    expect(lastHeader('If-None-Match')).toBe(etag ?? '"v1"')
  })

  it.each(['denied', 'network failure', 'wrong validator'])(
    'drops the cached body after %s', async (reason) => {
      const { fetchMock, lastHeader } = setupFetch()
      fetchMock.mockResolvedValueOnce(ok({ post: { title: 'private' } }, '"v1"'))
      await api.getPost(7, 'alice')

      if (reason === 'network failure') fetchMock.mockRejectedValueOnce(new TypeError('offline'))
      else fetchMock.mockResolvedValueOnce(reason === 'wrong validator' ? unchanged('"v2"') : denied())
      await expect(api.getPost(7, 'alice')).rejects.toThrow()
      fetchMock.mockResolvedValueOnce(unchanged('"v1"'))
      await expect(api.getPost(7, 'alice')).rejects.toMatchObject({ status: 304 })
      expect(lastHeader('If-None-Match')).toBeNull()
    },
  )

  it('drops previous accounts including guest, even after returning to the same account', async () => {
    const { fetchMock, lastHeader } = setupFetch()
    for (const token of ['alice', 'bob', null, 'alice']) {
      fetchMock.mockResolvedValueOnce(ok({ post: { title: token } }, '"v1"'))
      await api.getPost(7, token)
      expect(lastHeader('If-None-Match')).toBeNull()
    }
  })

  it.each([
    () => api.updatePost('alice', 7, { title: 'new' }),
    () => api.deletePost('alice', 7),
    () => api.setPostVisibility('alice', 7, 0),
    () => api.likePost('alice', 7),
    () => api.unlikePost('alice', 7),
    () => api.pinPost('alice', 7, 'day'),
    () => api.unpinPost('alice', 7),
    () => api.createComment('alice', 7, { content: 'hello' }),
    () => api.deleteComment('alice', 4, 7),
  ])('invalidates the affected post after mutation %#', async (mutate) => {
    const { fetchMock, lastHeader } = setupFetch()
    fetchMock.mockResolvedValueOnce(ok({}, '"v1"')).mockResolvedValueOnce(ok({}, '"other"'))
    await api.getPost(7, 'alice')
    await api.getPost(8, 'alice')
    fetchMock.mockResolvedValueOnce(ok({}))
    await mutate()
    fetchMock.mockResolvedValueOnce(ok({}, '"v2"')).mockResolvedValueOnce(unchanged('"other"'))
    await api.getPost(7, 'alice')
    expect(lastHeader('If-None-Match')).toBeNull()
    await api.getPost(8, 'alice')
    expect(lastHeader('If-None-Match')).toBe('"other"')
  })

  it.each(['edit', 'account change'])('discards a late response after %s', async (change) => {
    const { fetchMock, lastHeader } = setupFetch()
    let resolve!: (response: Response) => void
    fetchMock.mockImplementationOnce(() => new Promise<Response>((done) => { resolve = done }))
    const pending = api.getPost(7, 'alice')
    fetchMock.mockResolvedValueOnce(ok({}))
    if (change === 'edit') await api.updatePost('alice', 7, { title: 'new' })
    else await api.getPost(7, 'bob')
    resolve(ok({ post: { title: 'old' } }, '"v1"'))
    await expect(pending).rejects.toThrow()

    fetchMock.mockResolvedValueOnce(ok({}, '"v2"'))
    await api.getPost(7, 'alice')
    expect(lastHeader('If-None-Match')).toBeNull()
  })

  it('keeps the newer response when an earlier request completes later', async () => {
    const { fetchMock, lastHeader } = setupFetch()
    let resolve!: (response: Response) => void
    fetchMock.mockImplementationOnce(() => new Promise<Response>((done) => { resolve = done }))
    const earlier = api.getPost(7)
    fetchMock.mockResolvedValueOnce(ok({ post: { title: 'new' } }, '"v2"'))
    const newer = await api.getPost(7)
    resolve(ok({ post: { title: 'old' } }, '"v1"'))
    await earlier
    fetchMock.mockResolvedValueOnce(unchanged('"v2"'))
    expect(await api.getPost(7)).toBe(newer)
    expect(lastHeader('If-None-Match')).toBe('"v2"')
  })

  it('expires an entry after an idle hour', async () => {
    const { fetchMock, lastHeader } = setupFetch()
    vi.useFakeTimers()
    fetchMock.mockResolvedValueOnce(ok({}, '"v1"'))
    await api.getPost(7)
    vi.setSystemTime(Date.now() + 60 * 60 * 1000)
    fetchMock.mockResolvedValueOnce(ok({}, '"v1"'))
    await api.getPost(7)
    expect(lastHeader('If-None-Match')).toBeNull()
  })

  it('retains the twenty most recently viewed posts', async () => {
    const { fetchMock, lastHeader } = setupFetch()
    for (let id = 1; id <= 20; id++) {
      fetchMock.mockResolvedValueOnce(ok({}, '"v1"'))
      await api.getPost(id)
    }
    fetchMock.mockResolvedValueOnce(unchanged('"v1"')).mockResolvedValueOnce(ok({}, '"v1"'))
    await api.getPost(1)
    await api.getPost(21)
    fetchMock.mockResolvedValueOnce(unchanged('"v1"')).mockResolvedValueOnce(ok({}, '"v1"'))
    await api.getPost(1)
    expect(lastHeader('If-None-Match')).toBe('"v1"')
    await api.getPost(2)
    expect(lastHeader('If-None-Match')).toBeNull()
  })
})
