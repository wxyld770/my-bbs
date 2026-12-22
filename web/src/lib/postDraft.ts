export interface PostDraft {
  title: string
  content: string
}

function draftKey(userId: number) {
  return `my-bbs.post-draft.${userId}`
}

export function readPostDraft(userId: number): { draft: PostDraft | null; available: boolean } {
  let raw: string | null
  try {
    raw = localStorage.getItem(draftKey(userId))
  } catch {
    return { draft: null, available: false }
  }

  if (raw !== null) {
    try {
      const draft = JSON.parse(raw)
      if (typeof draft?.title === 'string' && typeof draft.content === 'string') {
        return { draft: { title: draft.title, content: draft.content }, available: true }
      }
    } catch {
      // The next edit replaces an unreadable draft.
    }
  }
  return { draft: null, available: true }
}

export function savePostDraft(userId: number, draft: PostDraft): boolean {
  try {
    const key = draftKey(userId)
    if (draft.title === '' && draft.content === '') localStorage.removeItem(key)
    else localStorage.setItem(key, JSON.stringify(draft))
    return true
  } catch {
    return false
  }
}

export function clearPostDraft(userId: number, expected: PostDraft): 'cleared' | 'changed' | 'unavailable' {
  const { draft, available } = readPostDraft(userId)
  if (!available) return 'unavailable'
  if (!draft) return 'cleared'
  if (draft.title !== expected.title || draft.content !== expected.content) return 'changed'
  try {
    localStorage.removeItem(draftKey(userId))
    return 'cleared'
  } catch {
    return 'unavailable'
  }
}
