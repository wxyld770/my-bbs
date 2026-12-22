import { useEffect, useRef, useState, type ChangeEvent, type FormEvent, type MouseEvent } from 'react'
import { Feather, FileUp, X } from 'lucide-react'
import { useAuth } from '../context/AuthContext'
import { useUI, type ComposerState } from '../context/UIContext'
import { api } from '../lib/api'
import { getErrorMessage } from '../lib/errors'
import { POST_CONTENT_MAX_BYTES, POST_TITLE_MAX_CHARS, readMarkdownFile } from '../lib/markdownFile'
import { clearPostDraft, readPostDraft, savePostDraft, type PostDraft } from '../lib/postDraft'
import { PostContent } from './PostContent'
import './ComposerDialog.css'

export function ComposerDialog() {
  const { composer } = useUI()
  const { user } = useAuth()
  if (!composer || !user || (composer.mode === 'edit' && composer.post.user_id !== user.id)) return null
  const key = composer.mode === 'edit' ? composer.post.id : 'new'
  return <ComposerForm key={`${user.id}-${key}`} composer={composer} userId={user.id} />
}

type DraftStatus = 'restored' | 'saved' | 'unavailable' | null

function ComposerForm({ composer, userId }: { composer: NonNullable<ComposerState>; userId: number }) {
  const { token, canWrite, isCurrentSession, handleSessionError } = useAuth()
  const { closeComposer, openAuth, notify, refreshContent } = useUI()
  const [initialDraft] = useState(() => composer.mode === 'create' ? readPostDraft(userId) : null)
  const [fields, setFields] = useState<PostDraft>(() => {
    if (composer.mode === 'edit') return { title: composer.post.title, content: composer.post.content }
    return initialDraft?.draft ?? { title: '', content: '' }
  })
  const { title, content } = fields
  const savedDraft = useRef(initialDraft?.draft ?? null)
  const [draftStatus, setDraftStatus] = useState<DraftStatus>(
    initialDraft?.available === false ? 'unavailable' : initialDraft?.draft ? 'restored' : null,
  )
  const [confirmDiscard, setConfirmDiscard] = useState(false)
  const mounted = useRef(true)
  const [preview, setPreview] = useState(false)
  const [importing, setImporting] = useState(false)
  const [pendingImport, setPendingImport] = useState<PostDraft | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || submitting) return
      if (confirmDiscard) setConfirmDiscard(false)
      else if (pendingImport) setPendingImport(null)
      else closeComposer()
    }
    const previousOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    window.addEventListener('keydown', onKeyDown)
    return () => {
      document.body.style.overflow = previousOverflow
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [closeComposer, confirmDiscard, pendingImport, submitting])

  const cleanTitle = title.trim()
  const titleLength = Array.from(cleanTitle).length
  const contentBytes = new Blob([content]).size
  const overLimit = titleLength > POST_TITLE_MAX_CHARS || contentBytes > POST_CONTENT_MAX_BYTES
  const titleChanged = composer.mode === 'edit' && cleanTitle !== composer.post.title.trim()
  const contentChanged = composer.mode === 'edit' && content !== composer.post.content
  const unchanged = composer.mode === 'edit' && !titleChanged && !contentChanged
  const fieldsDisabled = !canWrite || importing || submitting || confirmDiscard || Boolean(pendingImport)

  function changeFields(next: PostDraft) {
    setFields(next)
    if (composer.mode !== 'create') return
    if (savePostDraft(userId, next)) {
      savedDraft.current = next.title || next.content ? next : null
      setDraftStatus(savedDraft.current ? 'saved' : null)
    } else {
      setDraftStatus('unavailable')
    }
  }

  function discardDraft() {
    const result = clearPostDraft(userId, savedDraft.current ?? fields)
    if (result === 'unavailable' && savedDraft.current) {
      setError('未能清除之前保存在此浏览器的草稿，请重试。')
      setConfirmDiscard(false)
      return
    }
    if (result === 'changed') notify('info', '已保留其他页面更新的草稿')
    closeComposer()
  }

  function applyImport(draft: PostDraft) {
    changeFields(draft)
    setPendingImport(null)
    setPreview(false)
  }

  async function importFile(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0]
    event.target.value = ''
    if (!file || fieldsDisabled) return
    setError('')
    setImporting(true)
    try {
      const draft = await readMarkdownFile(file)
      if (!mounted.current || !isCurrentSession(token)) return
      if (title || content) setPendingImport(draft)
      else applyImport(draft)
    } catch (readError) {
      if (isCurrentSession(token)) setError(getErrorMessage(readError))
    } finally {
      setImporting(false)
    }
  }

  const onSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (unchanged || submitting || importing || pendingImport || confirmDiscard || overLimit) return
    setError('')
    if (!cleanTitle) {
      setPreview(false)
      setError('给这段话取一个标题吧')
      return
    }
    if (!content.trim()) {
      setPreview(false)
      setError('正文还没有内容')
      return
    }
    if (!token) {
      closeComposer()
      openAuth('login')
      return
    }
    if (!canWrite) {
      setError('账号已被禁言，当前为只读模式，不能发布或修改帖子。')
      return
    }
    const submittedToken = token
    const submittedDraft = savedDraft.current ?? fields

    setSubmitting(true)
    try {
      if (composer.mode === 'edit') {
        const changes = titleChanged
          ? { title: cleanTitle, ...(contentChanged && { content }) }
          : { content }
        await api.updatePost(submittedToken, composer.post.id, changes)
      } else {
        await api.createPost(submittedToken, { title: cleanTitle, content })
        const result = clearPostDraft(userId, submittedDraft)
        if (result === 'unavailable' && isCurrentSession(submittedToken)) {
          notify('info', '本地草稿未能清除')
        }
      }
      if (!isCurrentSession(submittedToken)) return
      closeComposer()
      refreshContent()
      notify('success', composer.mode === 'edit' ? '内容已更新' : '发布成功', composer.mode === 'edit' ? '修改已经保存。' : '你的话已经出现在广场上。')
    } catch (submitError) {
      if (!isCurrentSession(submittedToken)) return
      if (handleSessionError(submitError, submittedToken)) {
        closeComposer()
        openAuth('login')
        notify('info', '登录状态已失效', '请重新登录后继续。')
      } else {
        setError(getErrorMessage(submitError))
      }
    } finally {
      setSubmitting(false)
    }
  }

  const stopPropagation = (event: MouseEvent<HTMLDivElement>) => event.stopPropagation()

  return (
    <div className="dialog-backdrop" onMouseDown={() => !submitting && closeComposer()}>
      <div className="dialog dialog--wide" role="dialog" aria-modal="true" aria-labelledby="composer-title" onMouseDown={stopPropagation}>
        <div className="dialog__header">
          <div>
            <span className="eyebrow"><Feather size={14} aria-hidden="true" />{composer.mode === 'edit' ? '继续打磨' : '写给正在看的人'}</span>
            <h2 id="composer-title">{composer.mode === 'edit' ? '编辑帖子' : '说点什么'}</h2>
          </div>
          <button className="icon-button" type="button" onClick={closeComposer} aria-label="关闭" disabled={submitting}>
            <X size={18} aria-hidden="true" />
          </button>
        </div>
        <div className="dialog__body">
          <form onSubmit={onSubmit}>
            <div className="composer-toolbar">
              <div className="composer-modes" role="group" aria-label="编辑模式">
                <button type="button" aria-pressed={!preview} onClick={() => setPreview(false)}>编辑</button>
                <button type="button" aria-pressed={preview} onClick={() => setPreview(true)}>预览</button>
              </div>
              <button className="button button--soft button--small" type="button" onClick={() => fileInput.current?.click()} disabled={fieldsDisabled}>
                <FileUp size={16} aria-hidden="true" />{importing ? '正在导入…' : '导入 .md'}
              </button>
              <input ref={fileInput} type="file" accept=".md,.markdown" aria-label="选择 Markdown 文件" hidden onChange={importFile} disabled={fieldsDisabled} />
            </div>
            {pendingImport && (
              <div className="composer-replace">
                <p role="status">用《{pendingImport.title}》替换当前标题和正文？</p>
                <button className="button button--soft button--small" type="button" onClick={() => setPendingImport(null)} autoFocus>保留原文</button>
                <button className="button button--dark button--small" type="button" onClick={() => applyImport(pendingImport)} disabled={!canWrite}>替换并导入</button>
              </div>
            )}
            {preview ? (
              <section className="composer-preview article-card__body" aria-label="帖子预览">
                {cleanTitle && <h2 className="composer-preview__title">{cleanTitle}</h2>}
                {content.trim() ? <PostContent content={content} /> : <p className="field-help">填写正文后即可预览。</p>}
              </section>
            ) : (
              <>
                <div className="field">
                  <label htmlFor="post-title">标题 <span>{titleLength}/{POST_TITLE_MAX_CHARS}</span></label>
                  <input id="post-title" value={title} onChange={(event) => changeFields({ ...fields, title: event.target.value })} placeholder="一句话说清你想聊什么" required autoFocus disabled={fieldsDisabled} />
                </div>
                <div className="field composer-content">
                  <label htmlFor="post-content">正文 <span>{contentBytes.toLocaleString('zh-CN')}/65,535 字节</span></label>
                  <textarea id="post-content" value={content} onChange={(event) => changeFields({ ...fields, content: event.target.value })} placeholder="用 Markdown 写正文，支持标题、列表、链接和代码块。" required disabled={fieldsDisabled} />
                </div>
              </>
            )}
            {overLimit && <p className="form-error" role="alert">{titleLength > POST_TITLE_MAX_CHARS ? '标题最多 255 个字符。' : '正文最多 65,535 字节。'}</p>}
            {error && <p className="form-error" role="alert">{error}</p>}
            {composer.mode === 'create' && draftStatus && (
              <div className="composer-draft">
                {draftStatus === 'unavailable'
                  ? <p className="form-error" role="alert">此浏览器暂时无法保存草稿，请在关闭前复制内容。</p>
                  : <p className="field-help" role="status">{draftStatus === 'restored' ? '已恢复此浏览器的草稿' : '草稿已保存在此浏览器'}</p>}
                {Boolean(title || content || savedDraft.current) && !confirmDiscard && (
                  <button className="text-button" type="button" onClick={() => setConfirmDiscard(true)} disabled={importing || submitting || Boolean(pendingImport)}>丢弃草稿</button>
                )}
              </div>
            )}
            {confirmDiscard && (
              <div className="composer-replace">
                <p role="status">丢弃这篇草稿？标题和正文将从此浏览器移除。</p>
                <button className="button button--soft button--small" type="button" onClick={() => setConfirmDiscard(false)} autoFocus>继续编辑</button>
                <button className="button button--danger button--small" type="button" onClick={discardDraft}>确认丢弃</button>
              </div>
            )}
            <div className="form-actions">
              <button className="button button--soft" type="button" onClick={closeComposer} disabled={submitting}>{composer.mode === 'edit' ? '先不写了' : draftStatus === 'unavailable' ? '关闭编辑器' : '稍后再写'}</button>
              <button className="button button--primary" type="submit" disabled={fieldsDisabled || unchanged || overLimit}>
                {submitting ? '正在保存…' : composer.mode === 'edit' ? '保存修改' : '发布到广场'}
              </button>
            </div>
          </form>
        </div>
      </div>
    </div>
  )
}
