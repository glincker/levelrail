import { describe, expect, it } from 'vitest'
import { searchDocs, searchDocsGrouped } from './docsSearch'
import type { DocsManifest } from '../types/docs'

const manifest: DocsManifest = {
  categories: [],
  pages: {
    '/': {
      file: 'README.md',
      title: 'Levelrail docs',
      headings: [{ id: 'index', text: 'Index', level: 2 }],
      body: 'This index also happens to mention rollback strategy in passing.',
    },
    '/multi-node': {
      file: 'multi-node.md',
      title: 'Multi-node',
      headings: [
        {
          id: 'cordon-drain-uncordon',
          text: 'Cordon, drain, uncordon',
          level: 2,
        },
        {
          id: 'rotating-the-control-planes-mesh-key',
          text: "Rotating the control plane's mesh key",
          level: 3,
        },
      ],
      body: 'Nodes join the WireGuard mesh automatically once enrolled.',
    },
    '/troubleshooting': {
      file: 'troubleshooting.md',
      title: 'Troubleshooting',
      headings: [
        {
          id: 'tls-certificate-wont-issue',
          text: "TLS certificate won't issue",
          level: 3,
        },
      ],
      body: 'If a deploy fails, check the rollback target is still pinned before retrying.',
    },
  },
}

describe('searchDocs', () => {
  it('returns nothing for an empty query', () => {
    expect(searchDocs(manifest, '')).toEqual([])
    expect(searchDocs(manifest, '   ')).toEqual([])
  })

  it('matches a page title case-insensitively', () => {
    const results = searchDocs(manifest, 'troubleshoot')
    expect(results).toContainEqual({
      path: '/troubleshooting',
      title: 'Troubleshooting',
    })
  })

  it('matches a heading and includes it in the result', () => {
    const results = searchDocs(manifest, 'mesh key')
    expect(results).toContainEqual({
      path: '/multi-node',
      title: 'Multi-node',
      heading: {
        id: 'rotating-the-control-planes-mesh-key',
        text: "Rotating the control plane's mesh key",
        level: 3,
      },
    })
  })

  it('matches body text that appears in neither the title nor a heading', () => {
    const results = searchDocs(manifest, 'wireguard mesh')
    expect(results).toContainEqual({ path: '/multi-node', title: 'Multi-node' })
  })

  it('matches body text on a page whose title/headings do not otherwise match', () => {
    const results = searchDocs(manifest, 'pinned before retrying')
    expect(results).toEqual([
      { path: '/troubleshooting', title: 'Troubleshooting' },
    ])
  })

  it('does not add a redundant body-match entry when a heading already matched', () => {
    // "mesh" matches both the "...mesh key" heading and the page's body
    // excerpt; only the heading-level entry should show up.
    const results = searchDocs(manifest, 'mesh')
    expect(results).toEqual([
      {
        path: '/multi-node',
        title: 'Multi-node',
        heading: {
          id: 'rotating-the-control-planes-mesh-key',
          text: "Rotating the control plane's mesh key",
          level: 3,
        },
      },
    ])
  })

  it('never returns a result for the index page ("/")', () => {
    const results = searchDocs(manifest, 'index')
    expect(results.some((r) => r.path === '/')).toBe(false)
  })

  it('returns no results for a query that matches nothing', () => {
    expect(searchDocs(manifest, 'xyznotarealterm')).toEqual([])
  })
})

describe('searchDocsGrouped', () => {
  it('lists a page once with its matching headings, title matches first', () => {
    const hits = searchDocsGrouped(manifest, 'mesh')
    expect(hits.map((h) => h.path)).toEqual(['/multi-node'])
    expect(hits[0]?.headings.map((h) => h.id)).toEqual([
      'rotating-the-control-planes-mesh-key',
    ])
    const byTitle = searchDocsGrouped(manifest, 'troubleshooting')
    expect(byTitle[0]?.path).toBe('/troubleshooting')
  })

  it('ranks a heading match above a body-only match and skips the index page', () => {
    const hits = searchDocsGrouped(manifest, 'rollback')
    expect(hits.map((h) => h.path)).toEqual(['/troubleshooting'])
    expect(searchDocsGrouped(manifest, '')).toEqual([])
  })

  it('caps pages and headings', () => {
    const hits = searchDocsGrouped(manifest, 'e', { pages: 1, headings: 1 })
    expect(hits).toHaveLength(1)
    expect(hits[0]?.headings.length ?? 0).toBeLessThanOrEqual(1)
  })
})

describe('searchDocsGrouped with published sections', () => {
  const published: DocsManifest = {
    categories: [],
    pages: {
      '/guide': {
        file: 'guide.md',
        title: 'Guide',
        headings: [],
        body: 'covers coolify import',
        section: 'How-to guides / Migrating',
      },
      '/internal-report': {
        file: 'internal-report.md',
        title: 'Coolify internal report',
        headings: [],
        body: 'not published',
      },
    },
  }

  it('hides pages the hosted site does not publish and carries the section', () => {
    const hits = searchDocsGrouped(published, 'coolify')
    expect(hits.map((h) => h.path)).toEqual(['/guide'])
    expect(hits[0]?.section).toBe('How-to guides / Migrating')
  })
})

describe('searchDocsGrouped word matching', () => {
  it('matches several words in any order across title, headings and body', () => {
    const hits = searchDocsGrouped(manifest, 'mesh multi-node')
    expect(hits.map((h) => h.path)).toEqual(['/multi-node'])
    expect(
      searchDocsGrouped(manifest, 'wireguard nodes').map((h) => h.path),
    ).toEqual(['/multi-node'])
    expect(searchDocsGrouped(manifest, 'mesh rollback')).toEqual([])
  })

  it('prefers the page whose heading holds more of the words', () => {
    const hits = searchDocsGrouped(manifest, 'control mesh key')
    expect(hits[0]?.headings.map((h) => h.id)).toEqual([
      'rotating-the-control-planes-mesh-key',
    ])
  })
})

describe('search with split bodies', () => {
  const full: DocsManifest = {
    categories: [],
    pages: {
      '/alpha': {
        file: 'alpha.md',
        title: 'Alpha',
        headings: [{ id: 'setup', text: 'Setup', level: 2 }],
        body: 'configure the reverse proxy and certificates',
      },
      '/beta': {
        file: 'beta.md',
        title: 'Beta',
        headings: [],
        body: 'certificates renew automatically every night',
      },
    },
  }
  const slim: DocsManifest = {
    categories: [],
    pages: Object.fromEntries(
      Object.entries(full.pages).map(([k, v]) => [
        k,
        { ...v, body: undefined },
      ]),
    ),
  }
  const bodies = Object.fromEntries(
    Object.entries(full.pages).map(([k, v]) => [k, v.body ?? '']),
  )

  it.each(['certificates', 'reverse proxy', 'setup', 'alpha', 'nomatch'])(
    'gives identical results for %s',
    (q) => {
      expect(searchDocs(slim, q, bodies)).toEqual(searchDocs(full, q))
      expect(searchDocsGrouped(slim, q, undefined, bodies)).toEqual(
        searchDocsGrouped(full, q),
      )
    },
  )
})

describe('searchDocsGrouped in-app matching', () => {
  const pages: DocsManifest = {
    categories: [],
    pages: {
      '/api-reference': {
        file: 'api-reference.md',
        title: 'API reference',
        headings: [{ id: 'tokens', text: 'Tokens', level: 2 }],
      },
      '/backups': {
        file: 'backups.md',
        title: 'Backups',
        headings: [{ id: 'restore-and-retention', text: 'Restore', level: 2 }],
      },
      '/notes': {
        file: 'notes.md',
        title: 'Notes',
        headings: [],
      },
    },
  }
  const bodies = {
    '/notes': 'Use the api reference when you restore volumes late in a page.',
    '/backups': 'Snapshots run nightly.',
  }
  const opts = { includeUnpublished: true }
  const limits = { pages: 10, headings: 2 }

  it('matches multi-word queries across title, hyphens and body, title first', () => {
    const hits = searchDocsGrouped(pages, 'api reference', limits, bodies, opts)
    expect(hits.map((h) => h.path)).toEqual(['/api-reference', '/notes'])
  })

  it('finds a page by body text only', () => {
    const hits = searchDocsGrouped(pages, 'nightly', limits, bodies, opts)
    expect(hits.map((h) => h.path)).toEqual(['/backups'])
  })

  it('returns nothing when no word matches', () => {
    expect(searchDocsGrouped(pages, 'zzzz', limits, bodies, opts)).toEqual([])
  })
})
