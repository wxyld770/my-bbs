import { ExternalLink, ImageOff } from 'lucide-react'
import Markdown, { RuleType, sanitizer, type MarkdownToJSX } from 'markdown-to-jsx/react'
import { Fragment, useState, type ReactNode } from 'react'
import { copyToClipboard } from '../lib/clipboard'
import { isImageUrl } from '../lib/postContent'
import './PostContent.css'

export function PostContent({ content }: { content: string }) {
  return (
    <div className="post-content post-markdown">
      <Markdown options={options}>{content}</Markdown>
    </div>
  )
}

function safeMarkdownUrl(value: string, tag: string, attribute: string) {
  const safe = sanitizer(value, tag, attribute)
  if (!safe) return null
  try {
    const url = new URL(safe, window.location.href)
    if (tag === 'a' && url.protocol === 'mailto:') return safe
    if (!['https:', 'http:'].includes(url.protocol) || url.username || url.password) return null
    return safe
  } catch {
    return null
  }
}

const options: MarkdownToJSX.Options = {
  wrapper: Fragment,
  forceBlock: true,
  breaks: true,
  disableParsingRawHTML: true,
  disableFrontmatter: true,
  sanitizer: safeMarkdownUrl,
  overrides: {
    a: { props: { target: '_blank', rel: 'noopener noreferrer nofollow ugc' } },
    img: { props: { loading: 'lazy', decoding: 'async', referrerPolicy: 'no-referrer' } },
  },
  renderRule(next, node, renderChildren, state) {
    if (node.type === RuleType.codeBlock) {
      return <CodeBlock key={state.key} language={node.lang} text={node.text} />
    }
    if (node.type !== RuleType.paragraph) return next()

    // Older posts contain standalone image URLs, including between two lines of text.
    const parts: ReactNode[] = []
    const children = node.children
    let start = 0
    for (let index = 0; index < children.length; index++) {
      if (index > 0 && children[index - 1].type !== RuleType.breakLine) continue
      if (index + 1 < children.length && children[index + 1].type !== RuleType.breakLine) continue
      const image = standaloneImage(children[index])
      if (!image) continue
      if (start < index - 1) {
        parts.push(<p key={start}>{renderChildren(children.slice(start, index - 1), state)}</p>)
      }
      parts.push(<PostImage key={`${index}-${image.url}`} block={image} />)
      start = index + 2
    }
    if (parts.length === 0) return next()
    if (start < children.length) parts.push(<p key={start}>{renderChildren(children.slice(start), state)}</p>)
    return <Fragment key={state.key}>{parts}</Fragment>
  },
}

interface PostImageSource {
  url: string
  alt: string
}

function standaloneImage(node: MarkdownToJSX.ASTNode): PostImageSource | null {
  if (node.type === RuleType.image && node.target) {
    const url = safeMarkdownUrl(node.target, 'img', 'src')
    return url ? { url, alt: node.alt || '帖子图片' } : null
  }
  if (node.type !== RuleType.link || !node.target || !isImageUrl(node.target)) return null
  const label = node.children[0]
  if (node.children.length !== 1 || label.type !== RuleType.text || label.text !== node.target) return null
  return { url: node.target, alt: '帖子图片' }
}

function CodeBlock({ text, language }: { text: string; language?: string }) {
  const [message, setMessage] = useState('')
  async function copy() {
    try {
      await copyToClipboard(text)
      setMessage('已复制')
    } catch {
      setMessage('请选中代码手动复制')
    }
  }
  return (
    <div className="post-code">
      <div className="post-code__bar">
        {language && <span>{language}</span>}
        <button type="button" onClick={copy}>复制代码</button>
        <span role="status">{message}</span>
      </div>
      <pre><code>{text}</code></pre>
    </div>
  )
}

function PostImage({ block }: { block: PostImageSource }) {
  const [failed, setFailed] = useState(false)

  if (failed) {
    return (
      <a className="post-image-fallback" href={block.url} target="_blank" rel="noopener noreferrer nofollow">
        <ImageOff size={20} aria-hidden="true" />
        <span>
          图片加载失败，点击打开原图
          <small>{block.url}</small>
        </span>
        <ExternalLink size={17} aria-hidden="true" />
      </a>
    )
  }

  return (
    <figure className="post-image">
      <a href={block.url} target="_blank" rel="noopener noreferrer nofollow" aria-label="在新窗口查看原图">
        <img
          src={block.url}
          alt={block.alt}
          loading="lazy"
          decoding="async"
          referrerPolicy="no-referrer"
          onError={() => setFailed(true)}
        />
      </a>
      {block.alt !== '帖子图片' && <figcaption>{block.alt}</figcaption>}
    </figure>
  )
}
