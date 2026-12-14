import { render, waitFor } from '@testing-library/react'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { DocsRenderer } from './DocsRenderer'
import type { DocsManifest } from '../types/docs'

const navigate = vi.fn()
vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => navigate,
}))

const renderMermaidDiagrams = vi.hoisted(() =>
  vi.fn<
    (
      container: HTMLElement,
      isDark: boolean,
      isCurrent: () => boolean,
    ) => Promise<void>
  >(async () => {}),
)
vi.mock('../lib/renderMermaidDiagrams', () => ({ renderMermaidDiagrams }))

const manifest: DocsManifest = { categories: [], pages: {} }

beforeEach(() => {
  renderMermaidDiagrams.mockClear()
  document.documentElement.classList.remove('dark')
})

describe('DocsRenderer', () => {
  it('hydrates mermaid diagrams against the rendered container after mount', async () => {
    render(
      <DocsRenderer
        markdown={'```mermaid\nflowchart TD\n  A --> B\n```\n'}
        currentFile="architecture.md"
        manifest={manifest}
        docsBaseUrl=""
      />,
    )

    await waitFor(() => {
      expect(renderMermaidDiagrams).toHaveBeenCalledTimes(1)
    })
    const call = renderMermaidDiagrams.mock.calls[0]
    if (!call)
      throw new Error('expected renderMermaidDiagrams to have been called')
    const [container, isDark] = call
    expect(container).toBeInstanceOf(HTMLElement)
    expect(isDark).toBe(false)
  })

  it('passes isDark true when the document is in dark mode', async () => {
    document.documentElement.classList.add('dark')

    render(
      <DocsRenderer
        markdown={'# Title'}
        currentFile="x.md"
        manifest={manifest}
        docsBaseUrl=""
      />,
    )

    await waitFor(() => {
      expect(renderMermaidDiagrams).toHaveBeenCalledWith(
        expect.anything(),
        true,
        expect.any(Function),
      )
    })
  })

  it('a second theme toggle marks the first call stale, so a slow first render cannot win', async () => {
    render(
      <DocsRenderer
        markdown={'```mermaid\nflowchart TD\n  A --> B\n```\n'}
        currentFile="architecture.md"
        manifest={manifest}
        docsBaseUrl=""
      />,
    )
    await waitFor(() => {
      expect(renderMermaidDiagrams).toHaveBeenCalledTimes(1)
    })
    const [, , firstIsCurrent] = renderMermaidDiagrams.mock.calls[0] ?? []
    if (!firstIsCurrent) throw new Error('expected an isCurrent function')

    document.documentElement.classList.add('dark')
    await waitFor(() => {
      expect(renderMermaidDiagrams).toHaveBeenCalledTimes(2)
    })
    const [, , secondIsCurrent] = renderMermaidDiagrams.mock.calls[1] ?? []
    if (!secondIsCurrent) throw new Error('expected an isCurrent function')

    expect(firstIsCurrent()).toBe(false)
    expect(secondIsCurrent()).toBe(true)
  })
})

describe('DocsRenderer tabs', () => {
  it('moves selection with arrow keys using a roving tabindex', async () => {
    const { container } = render(
      <DocsRenderer
        markdown={
          '<Tabs>\n<Tab title="One">\na\n</Tab>\n<Tab title="Two">\nb\n</Tab>\n</Tabs>\n'
        }
        currentFile="x.md"
        manifest={manifest}
        docsBaseUrl=""
      />,
    )
    const tabs = container.querySelectorAll<HTMLElement>('[role="tab"]')
    expect(tabs).toHaveLength(2)
    tabs[0]?.focus()
    const { fireEvent } = await import('@testing-library/react')
    fireEvent.keyDown(tabs[0] as HTMLElement, { key: 'ArrowRight' })
    expect(tabs[1]?.getAttribute('aria-selected')).toBe('true')
    expect(tabs[1]?.tabIndex).toBe(0)
    expect(tabs[0]?.tabIndex).toBe(-1)
    expect(document.activeElement).toBe(tabs[1])
    const panels = container.querySelectorAll<HTMLElement>('[role="tabpanel"]')
    expect(panels[0]?.hidden).toBe(true)
    expect(panels[1]?.hidden).toBe(false)
  })
})
