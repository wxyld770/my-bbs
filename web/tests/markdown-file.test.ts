import { describe, expect, it, vi } from 'vitest'
import { downloadMarkdownFile, readMarkdownFile } from '../src/lib/markdownFile'

function captureDownload(title: string, content: string) {
  vi.useFakeTimers()
  let blob = new Blob()
  let filename = ''
  const revoke = vi.fn()
  vi.stubGlobal('URL', class extends URL {
    static createObjectURL(value: Blob) { blob = value; return 'blob:post-download' }
    static revokeObjectURL = revoke
  })
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
    expect(this.isConnected).toBe(true)
    expect(this.href).toBe('blob:post-download')
    filename = this.download
  })
  downloadMarkdownFile(title, content)
  expect(blob.type).toBe('text/markdown;charset=utf-8')
  expect(document.querySelector('[download]')).toBeNull()
  vi.runAllTimers()
  expect(revoke).toHaveBeenCalledWith('blob:post-download')
  return new File([blob], filename)
}

describe('Markdown files', () => {
  it('imports a BOM-prefixed heading and preserves the line endings and indentation of the body', async () => {
    const content = '    配置 = true\r\n\r\n## 步骤\r\n1. 部署\r\n'
    const file = new File(['\uFEFF\r\n# 教程 ###\r\n\r\n' + content], 'old-name.MD')
    expect(await readMarkdownFile(file)).toEqual({ title: '教程', content })
  })

  it('uses the filename as title and keeps the entire document when there is no opening H1', async () => {
    const content = '```md\n# 范例\n```\n'
    expect(await readMarkdownFile(new File([content], '野集.markdown'))).toEqual({ title: '野集', content })
  })

  it('round-trips the raw post, including a title containing literal Markdown and a multiline code block', async () => {
    const title = '教程/一：C# & &#10; [原文] \\*\n第二行 ###'
    const content = '\n# 样例\n\n```ts\n  const v = 1\n```\n\n'
    const file = captureDownload(title, content)
    expect(file.name).toMatch(/^教程_一.*\.md$/)
    expect(file.name).not.toMatch(/[<>:"/\\|?*\n]/)
    expect(await readMarkdownFile(file)).toEqual({ title, content })
  })

  it('uses a portable filename for a Windows device name', async () => {
    const file = captureDownload('CON', '正文')
    expect(file.name).toBe('_CON.md')
    expect(await file.text()).toBe('# CON\n\n正文')
  })

  it('supports full-sized UTF-8 posts and preserves the full title when shortening a filename', async () => {
    const title = '😊'.repeat(255)
    const content = '文'.repeat(21_845)
    const file = captureDownload(title, content)
    expect(new TextEncoder().encode(file.name).length).toBeLessThanOrEqual(255)
    expect(file.name).not.toContain('�')
    expect(await readMarkdownFile(file)).toEqual({ title, content })
  })

  it.each([
    [new File(['abc'], '帖子.pdf'), '请选择'],
    [new File([new Uint8Array([0xff, 0xfe, 0x30])], '帖子.md'), 'UTF-8'],
    [new File(['a\0b'], '帖子.md'), 'UTF-8'],
    [new File(['# 空标题之后\n\n  '], '帖子.md'), '没有正文'],
    [new File(['# ' + '😊'.repeat(256) + '\n正文'], '帖子.md'), '255'],
    [new File(['文'.repeat(21_846)], '帖子.md'), '65,535'],
  ])('explains why an invalid file cannot be imported', async (file, expected) => {
    await expect(readMarkdownFile(file)).rejects.toThrow(expected)
  })
})
