import type { Comment } from '../types'

export interface CommentThread {
  root: Comment
  replies: Comment[]
}

export function groupComments(comments: Comment[], removed: Set<number>): CommentThread[] {
  const visible = comments.filter((comment) => !removed.has(comment.id))
  const byId = new Map(visible.map((comment) => [comment.id, comment]))
  const rootById = new Map<number, Comment>()
  const groups = new Map<number, CommentThread>()
  for (const comment of visible) {
    // Missing or deleted parents start a locally readable thread. Following the
    // loaded chain again after pagination naturally joins it to its real root.
    const chain: number[] = []
    let root = comment
    while (!rootById.has(root.id)) {
      chain.push(root.id)
      const parent = root.reply_to && !root.reply_to.deleted && byId.get(root.reply_to.id)
      if (!parent) break
      root = parent
    }
    root = rootById.get(root.id) ?? root
    for (const id of chain) rootById.set(id, root)
    const group = groups.get(root.id) ?? { root, replies: [] }
    if (comment.id !== root.id) group.replies.push(comment)
    groups.set(root.id, group)
  }
  return [...groups.values()]
}
