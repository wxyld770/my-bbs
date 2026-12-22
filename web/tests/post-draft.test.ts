import { describe, expect, it, vi } from 'vitest'
import { clearPostDraft, readPostDraft, savePostDraft } from '../src/lib/postDraft'

describe('post draft storage', () => {
  it('keeps a newer draft and isolates other accounts when a pending publish finishes', () => {
    const submitted = { title: ' 教程 ', content: '    code\n\n' }
    const next = { ...submitted, content: submitted.content + '更新' }
    expect(savePostDraft(1, submitted)).toBe(true)
    expect(savePostDraft(2, submitted)).toBe(true)
    expect(savePostDraft(1, next)).toBe(true)
    expect(clearPostDraft(1, submitted)).toBe('changed')
    expect(readPostDraft(1).draft).toEqual(next)
    expect(clearPostDraft(1, next)).toBe('cleared')
    expect(readPostDraft(1).draft).toBeNull()
    expect(readPostDraft(2).draft).toEqual(submitted)
  })

  it.each(['{', '{"title":55,"content":"text"}'])('can replace an unreadable draft', (raw) => {
    const draft = { title: '', content: '  ' }
    savePostDraft(7, draft)
    const key = localStorage.key(0)!
    localStorage.setItem(key, raw)
    expect(readPostDraft(7)).toEqual({ available: true, draft: null })
    expect(savePostDraft(7, draft)).toBe(true)
    expect(readPostDraft(7).draft).toEqual(draft)
    expect(savePostDraft(7, { title: '', content: '' })).toBe(true)
    expect(localStorage.getItem(key)).toBeNull()
  })

  it('reports a storage failure while retaining the last successfully saved draft', () => {
    const draft = { title: '教程', content: '正文' }
    savePostDraft(1, draft)
    const denied = () => { throw new Error('Storage unavailable') }
    const storageRead = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(denied)
    expect(readPostDraft(1)).toEqual({ available: false, draft: null })
    expect(clearPostDraft(1, draft)).toBe('unavailable')
    storageRead.mockRestore()
    vi.spyOn(Storage.prototype, 'setItem').mockImplementationOnce(denied)
    expect(savePostDraft(1, { ...draft, content: '修改' })).toBe(false)
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementationOnce(denied)
    expect(clearPostDraft(1, draft)).toBe('unavailable')
    expect(readPostDraft(1).draft).toEqual(draft)
  })
})
