import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import DropLineDialog from './DropLineDialog'
import en from '../../locales/en/logPipeline.json'
import type { LogRule } from '../../types/logPipeline'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['logPipeline'],
  defaultNS: 'logPipeline',
  resources: { en: { logPipeline: en } },
  interpolation: { escapeValue: false },
})

const SIGNATURE = {
  id: 'aaa111',
  template: 'health probe answered <num>',
  level: 'info',
  count: 2,
  first_seen: '2026-10-11T00:01:00Z',
  last_seen: '2026-10-11T00:50:00Z',
  buckets: [2],
  sample: 'health probe answered 200',
}
const PATTERN = 'health\\s+probe\\s+answered\\s+-?\\d+(?:\\.\\d+)?[a-z%]{0,3}'
const HIT = {
  timestamp: '2026-10-11T00:01:00Z',
  stream: 'stdout',
  message: '<b>health probe answered 200</b>',
}
const MISS = { ...HIT, message: 'payment failed', level: 'error' }

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

// reads holds one rule list per pipeline GET; the last one repeats.
function stub(opts: {
  reads?: LogRule[][]
  put?: () => Response
  match?: boolean
  group?: (typeof HIT)[]
  all?: (typeof HIT)[]
}) {
  const reads = opts.reads ?? [[]]
  let n = 0
  const puts: LogRule[][] = []
  const previews: string[][] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url.endsWith('/preview')) {
        const body = JSON.parse(init?.body as string) as { lines: string[] }
        previews.push(body.lines)
        return Promise.resolve(
          json({
            lines: body.lines.map((message) => ({
              message,
              dropped: opts.match !== false && message.includes('health'),
            })),
          }),
        )
      }
      if (init?.method === 'PUT') {
        const body = JSON.parse(init.body as string) as { rules: LogRule[] }
        puts.push(body.rules)
        return Promise.resolve(opts.put?.() ?? json(body))
      }
      if (url.includes('/log-pipeline')) {
        const rules = reads[Math.min(n++, reads.length - 1)]
        return Promise.resolve(json({ rules }))
      }
      if (url.includes('/alerts')) return Promise.resolve(json([]))
      return Promise.resolve(
        json({
          entries: url.includes('signature=')
            ? (opts.group ?? [HIT])
            : (opts.all ?? [HIT, MISS]),
        }),
      )
    }),
  )
  return Object.assign(puts, { previews })
}

function open() {
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <DropLineDialog
          appName="web"
          signature={SIGNATURE}
          range={{
            from: new Date('2026-10-11T00:00:00Z'),
            to: new Date('2026-10-11T01:00:00Z'),
          }}
          onClose={() => undefined}
        />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

const saveButton = () => screen.getByRole('button', { name: en.drop.save })
const ready = () =>
  waitFor(() => expect(saveButton()).toHaveProperty('disabled', false), {
    timeout: 3000,
  })

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DropLineDialog', () => {
  it('counts loaded lines, adds to existing rules and can remove again', async () => {
    const other: LogRule = { kind: 'redact', pattern: 'token' }
    const mine: LogRule = { kind: 'drop', pattern: PATTERN }
    const puts = stub({ reads: [[other], [other], [other, mine]] })
    open()
    await ready()
    expect(screen.getByText(/1 of 2/)).toBeTruthy()
    expect(screen.getByText(HIT.message)).toBeTruthy()
    await userEvent.click(saveButton())
    expect(await screen.findByText(en.drop.status.saved)).toBeTruthy()
    expect(puts[0]).toEqual([other, mine])
    await userEvent.click(screen.getByRole('button', { name: en.drop.remove }))
    expect(await screen.findByText(en.drop.status.removed)).toBeTruthy()
    expect(puts[1]).toEqual([other])
  })

  it('allows the save when one group fills the newest lines', async () => {
    const noisy = Array.from({ length: 200 }, (_, i) => ({
      ...HIT,
      timestamp: new Date(Date.UTC(2026, 9, 11, 0, 0, i)).toISOString(),
    }))
    const { previews } = stub({ group: noisy, all: noisy })
    open()
    await ready()
    expect(screen.getByText(en.drop.nothingToCompare)).toBeTruthy()
    expect(screen.getByText(/100 of 100/)).toBeTruthy()
    expect(previews[0]).toHaveLength(103)
  })

  it('keeps the preview body under the limit in bytes', async () => {
    const wide = Array.from({ length: 100 }, (_, i) => ({
      ...HIT,
      message: `health ${i} ${'\u6f22'.repeat(2000)}`,
    }))
    const { previews } = stub({ group: wide, all: wide })
    open()
    await ready()
    const bytes = new TextEncoder().encode(JSON.stringify(previews[0])).length
    expect(bytes).toBeLessThan(181_000)
  })

  it('does not save when no line of the group matches', async () => {
    stub({ match: false })
    open()
    expect(
      await screen.findByText(en.drop.noMatch, undefined, { timeout: 3000 }),
    ).toBeTruthy()
    expect(saveButton()).toHaveProperty('disabled', true)
  })

  it('stops when the rules changed meanwhile', async () => {
    const puts = stub({ reads: [[], [{ kind: 'drop', pattern: 'other' }]] })
    open()
    await ready()
    await userEvent.click(saveButton())
    expect(await screen.findByText(en.drop.status.changed)).toBeTruthy()
    expect(puts).toHaveLength(0)
  })

  it('refuses a twenty first rule', async () => {
    const full = Array.from({ length: 20 }, (_, i) => ({
      kind: 'drop' as const,
      pattern: `rule number ${i}`,
    }))
    const puts = stub({ reads: [full] })
    open()
    await ready()
    await userEvent.click(saveButton())
    expect(
      await screen.findByText(en.drop.status.full.replace('{{max}}', '20')),
    ).toBeTruthy()
    expect(puts).toHaveLength(0)
  })

  it('reads again after a 5xx instead of resending', async () => {
    const puts = stub({ put: () => json({ error: 'boom' }, 502) })
    open()
    await ready()
    await userEvent.click(saveButton())
    expect(await screen.findByText(en.drop.status.notSaved)).toBeTruthy()
    expect(puts).toHaveLength(1)
  })
})
