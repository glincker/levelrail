import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { APP_BUNDLE_TEMPLATES, HOME_BUNDLE_PATHS } from './pageBundle'
import { fetchTimeline } from '../queries/appTimeline'
import { fetchAnalysisReports } from '../queries/analysisReports'
import { fetchDeployApprovals } from '../queries/deployApprovals'
import { sleepHistoryQueryOptions } from '../queries/sleepHistory'
import { pluginPanelsQueryOptions } from '../queries/pluginPanels'
import { anyAppsQueryOptions, appSampleQueryOptions } from '../queries/appPages'

// The bundle lists must spell the dashboard's own URLs; a renamed or retuned
// query that is not mirrored there silently stops being served from the bundle.
const APP = 'demo'
const listed = new Set([
  ...APP_BUNDLE_TEMPLATES.map((t) => t.replaceAll('{name}', APP)),
  ...HOME_BUNDLE_PATHS,
])

function sources(dir: string, out: string[] = []): string[] {
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, e.name)
    if (e.isDirectory()) sources(p, out)
    else if (
      /\.tsx?$/.test(e.name) &&
      !/\.(test|gen)\.|generated|pageBundle\.ts$/.test(e.name)
    )
      out.push(p)
  }
  return out
}

describe('page bundle lists against the dashboard queries', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('every enumerable query asks for a listed URL', async () => {
    const seen: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        seen.push(
          typeof input === 'string'
            ? input
            : input instanceof URL
              ? input.href
              : input.url,
        )
        return Promise.resolve(new Response('[]', { status: 200 }))
      }),
    )
    const ctx = { signal: new AbortController().signal } as never
    await fetchTimeline(APP)
    await fetchAnalysisReports(APP)
    await fetchDeployApprovals('pending', APP)
    const sleep = sleepHistoryQueryOptions(APP).queryFn as (c: never) => unknown
    await sleep(ctx)
    for (const slot of ['app-detail', 'dashboard'] as const) {
      const q = pluginPanelsQueryOptions(slot).queryFn as (c: never) => unknown
      await q(ctx)
    }
    await (anyAppsQueryOptions().queryFn as (c: never) => unknown)(ctx)
    await (appSampleQueryOptions().queryFn as (c: never) => unknown)(ctx)
    expect(seen.length).toBeGreaterThanOrEqual(8)
    const missing = seen.filter((u) => !listed.has(u))
    expect(missing).toEqual([])
  })

  it('every listed path is still requested somewhere in the sources', () => {
    const src = sources(join(__dirname, '..'))
      .map((f) => readFileSync(f, 'utf8'))
      .join('\n')
    const esc = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    // Some app reads are built per resource kind, so the app segment may be a variable.
    const slot = '(?:\\$\\{[^}]*\\}|[^`\'"]*)'
    const gone = [...APP_BUNDLE_TEMPLATES, ...HOME_BUNDLE_PATHS].filter((p) => {
      const base = p.split('?')[0] ?? p
      const loose = base
        .replace('/apps/{name}/', '/{kind}/{name}/')
        .replace('/diagnose/app/', '/diagnose/{kind}/')
      const re = (s: string) =>
        new RegExp(
          s
            .split(/\{name\}|\{kind\}/)
            .map(esc)
            .join(slot),
        )
      return !re(base).test(src) && !re(loose).test(src)
    })
    expect(gone).toEqual([])
  })
})
