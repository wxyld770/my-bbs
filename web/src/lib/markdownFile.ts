export const POST_TITLE_MAX_CHARS = 255
export const POST_CONTENT_MAX_BYTES = 65_535

const markdownExtension = /\.(?:md|markdown)$/i
const encoder = new TextEncoder()
// Allow room for an escaped heading, a UTF-8 BOM and the separating blank line.
const maxFileBytes = POST_CONTENT_MAX_BYTES + POST_TITLE_MAX_CHARS * 8 + 16
const bodySizeMessage = '正文不能超过 65,535 字节'

export async function readMarkdownFile(file: File): Promise<{ title: string; content: string }> {
  if (!markdownExtension.test(file.name)) throw new Error('请选择 .md 或 .markdown 文件')
  if (file.size > maxFileBytes) throw new Error(`文件过大，${bodySizeMessage}`)

  let source: string
  try {
    const bytes = await file.arrayBuffer()
    source = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
  } catch {
    throw new Error('无法读取文件，请选择 UTF-8 编码的 Markdown 文本文件')
  }
  if (source.includes('\0')) throw new Error('请选择 UTF-8 编码的 Markdown 文本文件')

  const heading = /^(?:[ \t]*(?:\r\n?|\n))* {0,3}#[ \t]+([^\r\n]*)(?:\r\n?|\n|$)/.exec(source)
  let title = file.name.replace(markdownExtension, '').trim() || '未命名帖子'
  let content = source
  if (heading) {
    const headingText = heading[1].trim().replace(/[ \t]+#+$/, '')
    // Read escaped punctuation and line breaks written by the download path as plain title text.
    title = headingText.replace(/\\([!-\/:-@\[-`{-~])|&#(10|13);/g,
      (_, literal: string | undefined, newline: string) => literal ?? String.fromCharCode(Number(newline))) || title
    content = source.slice(heading[0].length).replace(/^[ \t]*(?:\r\n?|\n)/, '')
  }
  if (Array.from(title).length > POST_TITLE_MAX_CHARS) throw new Error('帖子标题不能超过 255 个字符')
  if (!content.trim()) throw new Error('Markdown 文件没有正文')
  if (encoder.encode(content).byteLength > POST_CONTENT_MAX_BYTES) throw new Error(bodySizeMessage)
  return { title, content }
}

function downloadName(title: string): string {
  let base = title.replace(/[<>:"/\\|?*\u0000-\u001f\u007f\u202a-\u202e\u2066-\u2069]/g, '_').trim().replace(/^\.+/, '')
  if (/^(?:con|prn|aux|nul|com[1-9]|lpt[1-9])(?:[ .]|$)/i.test(base)) base = '_' + base
  // Reserve three bytes for ".md" without splitting a multibyte character.
  const { read } = encoder.encodeInto(base, new Uint8Array(252))
  return (base.slice(0, read).replace(/[ .]+$/, '') || '帖子') + '.md'
}

export function downloadMarkdownFile(title: string, content: string): void {
  const heading = title.replace(/[\\`*_\[\]<>~#&]/g, '\\$&').replace(/\r/g, '&#13;').replace(/\n/g, '&#10;')
  const blob = new Blob(['# ', heading, '\n\n', content], { type: 'text/markdown;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  try {
    link.href = url
    link.download = downloadName(title)
    document.body.appendChild(link)
    link.click()
  } finally {
    link.remove()
    // The browser may start reading the blob on the next task after the click.
    window.setTimeout(() => URL.revokeObjectURL(url), 1_000)
  }
}
