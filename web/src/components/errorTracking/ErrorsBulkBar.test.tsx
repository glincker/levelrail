import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import ErrorsBulkBar from './ErrorsBulkBar'
import commonEn from '../../locales/en/common.json'
import errorsEn from '../../locales/en/errors.json'
import type { ErrorIssue, ErrorStatus } from '../../types/errorTracking'
import { createTestQueryClient } from '@/test/testQueryClient'

const router = vi.hoisted(() => ({
  block: undefined as
    ((a: { next: { pathname: string } }) => boolean) | undefined,
}))
vi.mock('@tanstack/react-router', () => ({
  useBlocker: (o: { shouldBlockFn: typeof router.block }) => {
    router.block = o.shouldBlockFn
    return { status: 'idle' }
  },
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['errors', 'common'],
  defaultNS: 'errors',
  resources: { en: { errors: errorsEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

function issue(fingerprint: string, status: ErrorStatus): ErrorIssue {
  return {
    fingerprint,
    title: `boom ${fingerprint}`,
    level: 'error',
    status,
    count: 1,
    first_seen_ns: 1,
    last_seen_ns: 2,
    regressed: false,
  }
}

function mockApi(failing: string) {
  const now = new Map<string, ErrorStatus>([
    ['a', 'open'],
    ['b', 'ignored'],
    ['c', 'open'],
  ])
  const patches: [string, ErrorStatus][] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const fp = url.split('/').pop() ?? ''
      if (init?.method === 'PATCH') {
        if (fp === failing) {
          return Promise.resolve(
            new Response('{"error":"nope"}', { status: 400 }),
          )
        }
        const { status } = JSON.parse(init.body as string) as {
          status: ErrorStatus
        }
        now.set(fp, status)
        patches.push([fp, status])
      }
      return Promise.resolve(
        new Response(
          JSON.stringify({ issue: { status: now.get(fp) }, events: [] }),
          { status: 200 },
        ),
      )
    }),
  )
  return patches
}

describe('ErrorsBulkBar', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('resolves the ticked errors, reports a failure and undoes to the old statuses', async () => {
    const patches = mockApi('c')
    const settled = vi.fn()
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <ErrorsBulkBar
            app="web"
            shown={3}
            selected={[
              issue('a', 'open'),
              issue('b', 'ignored'),
              issue('c', 'open'),
            ]}
            canWrite
            onSelectAll={() => {}}
            onSettled={settled}
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'Resolve' }))
    expect(await screen.findByText('Resolve 3 errors?')).toBeInTheDocument()
    const confirm = screen.getAllByRole('button', { name: 'Resolve' }).at(-1)
    if (confirm) fireEvent.click(confirm)

    expect(await screen.findByText('2 resolved.')).toBeInTheDocument()
    expect(screen.getByText('boom c')).toBeInTheDocument()
    expect(settled).toHaveBeenCalledWith(['a', 'b'])
    expect(router.block?.({ next: { pathname: '/login' } })).toBe(false)
    expect(router.block?.({ next: { pathname: '/apps' } })).toBe(true)

    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(await screen.findByText('2 restored.')).toBeInTheDocument()
    expect(patches.slice(2)).toEqual([
      ['a', 'open'],
      ['b', 'ignored'],
    ])
  })
})
