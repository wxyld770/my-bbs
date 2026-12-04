import type { Comment } from '../types'

interface ThreadRow {
  comment: Comment
  depth: number
}

// A context window can start inside a thread. Show those replies immediately
// and attach them to the parent when an earlier page brings it into view.
export function threadRows(comments: Comment[], removed: Set<number>): ThreadRow[] {
  const visible = comments.filter((comment) => !removed.has(comment.id))
  const loaded = new Set(visible.map((comment) => comment.id))
  const children = new Map<number, Comment[]>()
  const roots: ThreadRow[] = []
  for (const comment of visible) {
    const parent = comment.reply_to
    if (parent && !parent.deleted && loaded.has(parent.id)) {
      const siblings = children.get(parent.id)
      if (siblings) siblings.push(comment)
      else children.set(parent.id, [comment])
    } else {
      roots.push({ comment, depth: parent ? 1 : 0 })
    }
  }
  const rows: ThreadRow[] = []
  const stack = roots.reverse()
  while (stack.length > 0) {
    const row = stack.pop()!
    rows.push(row)
    const replies = children.get(row.comment.id) ?? []
    for (let i = replies.length - 1; i >= 0; i--) stack.push({ comment: replies[i], depth: row.depth + 1 })
  }
  return rows
}
