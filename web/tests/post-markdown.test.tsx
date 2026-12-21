import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { PostContent } from '../src/components/PostContent'

describe('post Markdown', () => {
  it('renders formatted content and copies only the selected code block with its indentation', async () => {
    const copy = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', Object.create(navigator, { clipboard: { value: { writeText: copy } } }))
    const source = [
      '## 步骤', '', '1. 打开[文档](https://example.com/doc)', '2. 配置', '',
      '```yaml', 'site:', '  port: 8080', '  sample: https://example.com/code.png', '```',
    ]
    const { container } = render(<PostContent content={source.join('\n')} />)

    expect(screen.getByRole('heading', { name: '步骤', level: 2 })).toBeTruthy()
    expect(screen.getAllByRole('listitem')).toHaveLength(2)
    const link = screen.getByRole('link', { name: '文档' })
    expect(link.getAttribute('href')).toBe('https://example.com/doc')
    expect(link.getAttribute('target')).toBe('_blank')
    const code = 'site:\n  port: 8080\n  sample: https://example.com/code.png'
    expect(container.querySelector('pre code')?.textContent).toBe(code)
    expect(screen.queryByRole('img')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: '复制代码' }))
    await screen.findByText('已复制')
    expect(copy).toHaveBeenCalledExactlyOnceWith(code)
  })

  it('preserves plain line breaks and standalone legacy images amongst text', () => {
    const url = 'https://example.com/screenshot.png?width=640'
    const content = ['第一行', '第二行', url, '![说明](https://example.com/diagram.webp)', '末行'].join('\n')
    const { container } = render(<PostContent content={content} />)
    expect(container.querySelector('p br')).toBeTruthy()
    expect(screen.getByText('末行')).toBeTruthy()
    const image = screen.getByRole('img', { name: '帖子图片' })
    expect(image.getAttribute('src')).toBe(url)
    expect(screen.getByRole('img', { name: '说明' })).toBeTruthy()
    fireEvent.error(image)
    expect(screen.getByRole('link', { name: /图片加载失败/ }).getAttribute('href')).toBe(url)
  })

  it('treats raw HTML as text and limits active URLs in links and images', () => {
    const source = [
      '<button>示例按钮</button>', '',
      '[文档](file:///tmp/example.md)', '',
      '![私有图片](https://name:example@example.com/image.png)', '',
      'https://example.com/normal',
    ]
    const { container } = render(<PostContent content={source.join('\n')} />)
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.getByText('<button>示例按钮</button>')).toBeTruthy()
    expect(Array.from(container.querySelectorAll('[src]'))).toHaveLength(0)
    const links = screen.getAllByRole('link')
    expect(links).toHaveLength(1)
    expect(links[0].getAttribute('href')).toBe('https://example.com/normal')
  })
})
