import { describe, expect, it } from 'vitest'
import { renderDocsMarkdown } from './renderDocsMarkdown'
import type { DocsManifest } from '../types/docs'

const manifest: DocsManifest = {
  categories: [],
  pages: {
    '/environments': {
      file: 'environments.md',
      title: 'Environments',
      headings: [],
    },
  },
}
const render = (md: string) =>
  renderDocsMarkdown(md, 'getting-started.md', manifest, 'https://docs.example')

describe('mintlify tags', () => {
  it.each([
    ['Note', 'note'],
    ['Tip', 'tip'],
    ['Warning', 'warning'],
    ['Info', 'info'],
  ])('renders <%s> as a callout with markdown inside', (tag, kind) => {
    const html = render(`<${tag}>\nUse **bold** and \`code\`.\n</${tag}>\n`)
    expect(html).toContain(`data-kind="${kind}"`)
    expect(html).toContain('<strong>bold</strong>')
    expect(html).not.toContain(`<${tag}`)
  })

  it('renders Steps with titled steps and nested markdown', () => {
    const html = render(
      '<Steps>\n<Step title="Install">\nRun `x`.\n\n- one\n- two\n</Step>\n<Step title="Open">\nGo.\n</Step>\n</Steps>\n',
    )
    expect(html.match(/class="docs-step"/g)).toHaveLength(2)
    expect(html).toContain('docs-step-title">Install<')
    expect(html).toContain('<li>one</li>')
  })

  it('renders accessible tabs with one visible panel', () => {
    const html = render(
      '<Tabs>\n<Tab title="CLI">\nfirst\n</Tab>\n<Tab title="Dashboard">\nsecond\n</Tab>\n</Tabs>\n',
    )
    expect(html.match(/role="tab"/g)).toHaveLength(2)
    expect(html).toContain('aria-selected="true" tabindex="0">CLI')
    expect(html).toContain('aria-selected="false" tabindex="-1">Dashboard')
    expect(html.match(/ hidden>/g)).toHaveLength(1)
  })

  it('renders a CodeGroup as tabs labelled by the fence info', () => {
    const html = render(
      '<CodeGroup>\n```bash Environment\nexport A=1\n```\n```bash Verify\ncurl x\n```\n</CodeGroup>\n',
    )
    expect(html).toContain('>Environment</button>')
    expect(html).toContain('>Verify</button>')
    expect(html).toContain('export A=1')
  })

  it('renders Accordion as details/summary', () => {
    const html = render(
      '<AccordionGroup>\n<Accordion title="Why?">\nBecause.\n</Accordion>\n</AccordionGroup>\n',
    )
    expect(html).toContain('<details class="docs-accordion"')
    expect(html).toContain('<span>Why?</span>')
  })

  it('keeps an Accordion id and opens it when it is the hash', () => {
    const source = '<Accordion title="Why?" id="why">\nBecause.\n</Accordion>\n'
    expect(render(source)).toContain('id="why"><summary')
    window.location.hash = '#why'
    expect(render(source)).toContain('id="why" open>')
    window.location.hash = ''
  })

  it('routes internal cards through the docs mapping and opens external ones in a tab', () => {
    const html = render(
      '<CardGroup cols={3}>\n<Card title="Envs" href="/environments">\n\nText.\n\n</Card>\n<Card title="Out" href="https://example.com/x">\nx\n</Card>\n</CardGroup>\n',
    )
    expect(html).toContain('data-cols="3"')
    expect(html).toContain('href="/help/environments"')
    expect(html).toContain('data-internal-doc="true"')
    expect(html).toContain('href="https://example.com/x" target="_blank"')
  })

  it('adds a title and language label to a fenced block', () => {
    const html = render('```bash title="install"\nls\n```\n')
    expect(html).toContain('docs-code-title">install<')
    expect(html).toContain('docs-code-lang">bash<')
  })

  it('degrades an unknown tag to plain text', () => {
    const html = render('<Mystery foo="1">\nhello\n</Mystery>\n')
    expect(html).not.toContain('<Mystery')
    expect(html).toContain('hello')
  })

  it('never lets injected markup through', () => {
    const html = render(
      '<Note title="x">\n<script>alert(1)</script>\n<img src=x onerror=alert(1)>\n<a href="javascript:alert(1)">y</a>\n</Note>\n<Card title="\\"><script>" href="/environments">\nz\n</Card>\n',
    )
    expect(html).not.toContain('<script')
    expect(html).not.toContain('onerror')
    expect(html).not.toContain('javascript:')
  })
})

describe('docsNeighbours', () => {
  it('follows the published navigation order', async () => {
    const { docsNeighbours } = await import('./docsPaths')
    const page = (title: string) => ({
      file: `${title}.md`,
      title,
      headings: [],
      section: 'Docs',
    })
    const m: DocsManifest = {
      categories: [],
      pages: { '/a': page('A'), '/b': page('B'), '/c': page('C') },
    }
    const n = docsNeighbours(m, '/b')
    expect(n.prev?.route).toBe('/a')
    expect(n.next?.route).toBe('/c')
    expect(docsNeighbours(m, '/a').prev).toBeNull()
  })
})
