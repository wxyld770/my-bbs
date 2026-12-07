import { useEffect, useState } from 'react'
import { useAuth } from '../context/AuthContext'
import { api } from './api'

const UNREAD_COUNT_CHANGED = 'reply-notifications:refresh-count'

export function refreshReplyUnreadCount() {
  window.dispatchEvent(new Event(UNREAD_COUNT_CHANGED))
}

export function useReplyUnreadCount() {
  const { token, isAuthenticated, isCurrentSession, handleSessionError } = useAuth()
  const [result, setResult] = useState<{ token: string; count: number } | null>(null)

  useEffect(() => {
    if (!token || !isAuthenticated) {
      setResult(null)
      return
    }
    let pending: AbortController | undefined
    const refresh = async () => {
      pending?.abort()
      const controller = new AbortController()
      pending = controller
      try {
        const { count } = await api.getReplyUnreadCount(token, controller.signal)
        if (!controller.signal.aborted && isCurrentSession(token)) setResult({ token, count })
      } catch (error) {
        if (!controller.signal.aborted && isCurrentSession(token)) handleSessionError(error, token)
      }
    }
    const onVisible = () => {
      if (document.visibilityState === 'visible') void refresh()
    }
    void refresh()
    document.addEventListener('visibilitychange', onVisible)
    window.addEventListener('focus', onVisible)
    window.addEventListener(UNREAD_COUNT_CHANGED, refresh)
    return () => {
      pending?.abort()
      document.removeEventListener('visibilitychange', onVisible)
      window.removeEventListener('focus', onVisible)
      window.removeEventListener(UNREAD_COUNT_CHANGED, refresh)
    }
  }, [token, isAuthenticated, isCurrentSession, handleSessionError])

  return result && result.token === token && isAuthenticated ? result.count : 0
}
