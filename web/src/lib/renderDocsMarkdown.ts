import { Marked } from 'marked'
import type { Tokens } from 'marked'
import { stripFrontmatter } from './frontmatter'
import { resolveDocLink, resolveDocImageSrc } from './docsLinks'
import { stripHeadingId, uniqueSlug } from './slugify'
import { escapeHtml, vitepressContainerExtension } from './vitepressContainers'
import {
  createMintlifyExtension,
  parseFenceInfo,
  renderFence,
  sanitizeDocsHtml,
} from './mintlifyTags'
import type { DocsManifest } from '../types/docs'

interface RenderState {
  currentFile: string
  manifest: DocsManifest
  docsBaseUrl: string
  headingIds: Map<string, number>
  idCounter: number
}

const emptyManifest: DocsManifest = { categories: [], pages: {} }
let state: RenderState = {
  currentFile: '',
  manifest: emptyManifest,
  docsBaseUrl: '',
  headingIds: new Map(),
  idCounter: 0,
}

// One Marked instance for the whole app, with custom renderers reading
// mutable `state` set fresh at the top of each renderDocsMarkdown call.
// Safe because rendering is synchronous and single-threaded; not safe to
// call renderDocsMarkdown concurrently from a worker, which this app
// never does.
const md = new Marked({ gfm: true })
md.use({
  extensions: [
    vitepressContainerExtension,
    createMintlifyExtension(() => ({
      resolve: (href) =>
        resolveDocLink(
          href,
          state.currentFile,
          state.manifest,
          state.docsBaseUrl,
        ),
      nextId: () => ++state.idCounter,
    })),
  ],
  renderer: {
    heading(token: Tokens.Heading) {
      const id = uniqueSlug(token.text, state.headingIds)
      const inner = stripHeadingId(this.parser.parseInline(token.tokens))
      return `<h${token.depth} id="${id}" class="group scroll-mt-20 font-semibold text-foreground">${inner}</h${token.depth}>`
    },
    link(token: Tokens.Link) {
      const resolved = resolveDocLink(
        token.href,
        state.currentFile,
        state.manifest,
        state.docsBaseUrl,
      )
      const inner = this.parser.parseInline(token.tokens)
      if (!resolved.linkable) {
        return `<span class="text-muted-foreground">${inner}</span>`
      }
      const attrs = resolved.external
        ? ' target="_blank" rel="noreferrer"'
        : resolved.href.startsWith('#')
          ? ''
          : ' data-internal-doc="true"'
      return `<a href="${resolved.href}"${attrs} class="text-primary underline underline-offset-2 hover:no-underline">${inner}</a>`
    },
    image(token: Tokens.Image) {
      const src = resolveDocImageSrc(token.href, state.currentFile)
      const alt = escapeHtml(token.text)
      const title = token.title ? ` title="${escapeHtml(token.title)}"` : ''
      return `<img src="${src}" alt="${alt}"${title} class="my-4 rounded-lg border border-border" />`
    },
    html(token: Tokens.HTML | Tokens.Tag) {
      return sanitizeDocsHtml(token.text)
    },
    code(token: Tokens.Code) {
      if (token.lang !== 'mermaid') {
        return `${renderFence(token.text, parseFenceInfo(token.lang ?? ''), true)}\n`
      }
      // DocsRenderer hydrates this placeholder into an SVG in a useEffect
      // (mermaid needs a live DOM node); the raw source stays visible
      // here as a fallback if that render pass never runs.
      const source = encodeURIComponent(token.text)
      return `<div class="mermaid-diagram not-prose my-4" data-mermaid-source="${source}"><pre class="overflow-x-auto rounded-lg bg-muted p-3 text-xs">${escapeHtml(token.text)}</pre></div>`
    },
  },
})

export function renderDocsMarkdown(
  markdown: string,
  currentFile: string,
  manifest: DocsManifest,
  docsBaseUrl: string,
): string {
  state = {
    currentFile,
    manifest,
    docsBaseUrl,
    headingIds: new Map(),
    idCounter: 0,
  }
  return md.parse(stripFrontmatter(markdown), { async: false })
}
