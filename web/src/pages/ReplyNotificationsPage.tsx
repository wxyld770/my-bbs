import { ArrowRight, Inbox, LogIn, RefreshCw } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { Avatar } from '../components/Avatar'
import { MessageNavigation } from '../components/MessageNavigation'
import { useAuth } from '../context/AuthContext'
import { useUI } from '../context/UIContext'
import { api } from '../lib/api'
import { getErrorMessage } from '../lib/errors'
import { formatDateTime, formatRelativeTime, getDisplayName } from '../lib/format'
import { refreshReplyUnreadCount } from '../lib/replyNotifications'
import type { ReplyNotification } from '../types'

export function ReplyNotificationsPage() {
  const { token, user, isBootstrapping } = useAuth()
  const { openAuth } = useUI()
  const { key } = useLocation()
  if (isBootstrapping) {
    return <div className="page-wrap"><div className="skeleton-card" aria-label="正在加载消息" /></div>
  }
  if (!token || !user) {
    return (
      <div className="page-wrap">
        <div className="empty-state">
          <div className="empty-state__icon"><LogIn size={23} aria-hidden="true" /></div>
          <h2>登录后查看评论和回复</h2>
          <button className="button button--dark" type="button" onClick={() => openAuth('login')}>去登录</button>
        </div>
      </div>
    )
  }
  return <ReplyInbox key={JSON.stringify([token, user.id, key])} token={token} ownerId={user.id} />
}

function ReplyInbox({ token, ownerId }: { token: string; ownerId: number }) {
  const { isCurrentSession, handleSessionError } = useAuth()
  const { openAuth } = useUI()
  const [rows, setRows] = useState<ReplyNotification[]>([])
  const [hasMore, setHasMore] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const pending = useRef<AbortController | null>(null)

  const load = useCallback(async (before?: number) => {
    pending.current?.abort()
    const controller = new AbortController()
    pending.current = controller
    const current = () => !controller.signal.aborted && isCurrentSession(token)
    setError('')
    setLoading(true)
    if (before === undefined) {
      setRows([])
      setHasMore(false)
    }
    try {
      const page = await api.listReplyNotifications(token, before, controller.signal)
      if (!current()) return
      setRows((previous) => before === undefined ? page.list : [...previous, ...page.list])
      setHasMore(page.hasMore && page.list.length > 0)
    } catch (loadError) {
      if (!current()) return
      if (handleSessionError(loadError, token)) openAuth('login')
      else setError(getErrorMessage(loadError))
    } finally {
      if (current()) setLoading(false)
    }
  }, [handleSessionError, isCurrentSession, openAuth, token])

  useEffect(() => {
    refreshReplyUnreadCount()
    void load()
    const onVisible = () => {
      if (document.visibilityState === 'visible') void load()
    }
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      pending.current?.abort()
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [load])

  return (
    <div className="page-wrap messages-page">
      <MessageNavigation />
      <section aria-labelledby="reply-notifications-title" aria-busy={loading}>
        <div className="section-heading"><h1 id="reply-notifications-title">回复我的</h1></div>
        {rows.length > 0 ? (
          <>
            <div className="message-list">
              {rows.map((row) => <ReplyCard key={row.id} row={row} ownerId={ownerId} />)}
            </div>
            {error && <p className="form-error message-list__error" role="alert">{error}</p>}
            {hasMore && (
              <div className="load-more">
                <button className="button button--soft" type="button" disabled={loading} onClick={() => void load(rows[rows.length - 1].id)}>
                  {loading ? '加载中…' : '继续加载'}<ArrowRight size={15} aria-hidden="true" />
                </button>
              </div>
            )}
          </>
        ) : loading ? (
          <div className="message-list" aria-label="正在加载通知"><div className="skeleton-card" /></div>
        ) : error ? (
          <div className="error-state">
            <h2>暂时无法加载通知</h2>
            <p role="alert">{error}</p>
            <button className="button button--soft" type="button" onClick={() => void load()}><RefreshCw size={16} aria-hidden="true" />重新加载</button>
          </div>
        ) : (
          <div className="empty-state">
            <div className="empty-state__icon"><Inbox size={23} aria-hidden="true" /></div>
            <h2>还没有收到评论或回复</h2>
            <p>有人评论你的帖子或回复你的评论时，会在这里提醒你。</p>
          </div>
        )}
      </section>
    </div>
  )
}

function ReplyCard({ row, ownerId }: { row: ReplyNotification; ownerId: number }) {
  const unread = row.read_at === null
  return (
    <Link
      to={`/post/${row.post_id}#comment-${row.reply_comment_id}`}
      state={unread ? { replyNotification: { id: row.id, postId: row.post_id, commentId: row.reply_comment_id, ownerId } } : undefined}
      className={`message-card reply-card${unread ? ' reply-card--unread' : ''}`}
    >
      <div className="message-card__header">
        <div className="message-card__author">
          <Avatar user={row.reply_author} size="sm" />
          <span>
            <strong>{getDisplayName(row.reply_author)}</strong>
            <small>{row.kind === 'post_comment' ? '评论了你的帖子' : '回复了你的评论'}</small>
          </span>
        </div>
        <div className="reply-card__status">
          {unread && <span className="reply-card__unread">未读</span>}
          <time dateTime={row.create_time} title={formatDateTime(row.create_time)}>{formatRelativeTime(row.create_time)}</time>
        </div>
      </div>
      <p className="message-card__content">{row.excerpt}</p>
      <span className="reply-card__post">《{row.post_title}》</span>
    </Link>
  )
}
