import { describe, expect, it } from 'vitest'
import {
  buildDocsManifest,
  encodePathIndex,
  encodeSearchBodies,
} from './docsManifest.js'
import type { ShippedDocsManifest } from '../src/types/docs.js'

describe('encodePathIndex', () => {
  it('round-trips the path set', () => {
    const paths = [
      '/guides/a',
      '/guides/ab',
      '/security',
      '/guides',
      '/x',
      '/deploy-config-one',
      '/deploy-config-two',
      '/deploy-config/three',
      '/z/deploy-config',
    ]
    const src = encodePathIndex(paths).replace('export default ', 'return ')
    // The generated module is trusted build output; evaluating it checks the real decoder.
    // eslint-disable-next-line @typescript-eslint/no-implied-eval
    const run = new Function(src) as () => Set<string>
    expect([...run()].sort()).toEqual([...paths].sort())
  })
})

describe('encodeSearchBodies', () => {
  const bodies: Record<string, string> = {
    '/a': 'Deploy your application with the deploy command. Deploy twice.',
    '/b': 'Backups protect your application data; backups run nightly, backups restore.',
    '/c': 'Configure domains and certificates. Certificates renew; certificates expire. Deploy ok.',
    '/d': 'Naïve café text with ünïcode and ’quotes’ stays intact: application application.',
  }
  const run = () => {
    const src = encodeSearchBodies(bodies).replace('export default ', 'return ')
    // The generated module is trusted build output; evaluating it checks the real decoder.
    // eslint-disable-next-line @typescript-eslint/no-implied-eval
    const fn = new Function(
      `${src.replace(/;return b$/, '')};return b`,
    ) as () => Record<string, string>
    return fn()
  }
  const top = (b: Record<string, string>, q: string) =>
    Object.entries(b)
      .map(([k, v]) => [k, v.toLowerCase().split(q).length - 1] as const)
      .filter(([, n]) => n > 0)
      .sort((x, y) => y[1] - x[1] || x[0].localeCompare(y[0]))
      .map(([k]) => k)

  it('round-trips every body and keeps the same top hits', () => {
    const out = run()
    expect(out).toEqual(bodies)
    for (const q of ['deploy', 'backups', 'certificates']) {
      expect(top(out, q)).toEqual(top(bodies, q))
    }
  })
})

// Loaded by a runtime path: the node type project cannot type-check app modules.
type Hydrate = (m: ShippedDocsManifest) => ReturnType<typeof buildDocsManifest>
const loaderModule = '../src/lib/docsManifestLoader'
const shippedModule = 'virtual:docs-manifest'

describe('shipped manifest headings', () => {
  it('rebuild the same anchor ids the build computed', async () => {
    const full = buildDocsManifest()
    const { hydrateDocsManifest } = (await import(
      /* @vite-ignore */ loaderModule
    )) as { hydrateDocsManifest: Hydrate }
    const shipped = (
      (await import(/* @vite-ignore */ shippedModule)) as {
        default: ShippedDocsManifest
      }
    ).default
    const hydrated = hydrateDocsManifest(shipped)
    expect(Object.keys(hydrated.pages).length).toBeGreaterThan(20)
    for (const [route, page] of Object.entries(full.pages)) {
      expect(hydrated.pages[route]?.headings, route).toEqual(page.headings)
    }
  })
})
