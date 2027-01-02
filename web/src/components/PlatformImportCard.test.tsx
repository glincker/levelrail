import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { PlatformImportCard } from './PlatformImportCard'
import { ImportPasteField } from './PlatformImportSourceFields'
import { importSource } from '../lib/platformImportSources'
import { oversizedFile, unreadableFile } from '../test/badFiles'
import type { PlatformImportReport } from '../queries/platformImport'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    params,
  }: {
    children: ReactNode
    params?: { name: string }
  }) => <a href={`/x/${params?.name ?? ''}`}>{children}</a>,
}))

const discoverReport: PlatformImportReport = {
  platform: 'coolify',
  counts: { mapped: 1, 'needs-attention': 1, unsupported: 1 },
  notes: ['Databases are created empty.'],
  items: [
    {
      kind: 'app',
      source_id: 'a1',
      source_name: 'web',
      target: 'web',
      status: 'mapped',
    },
    {
      kind: 'database',
      source_id: 'd1',
      source_name: 'main-db',
      target: 'main-db',
      status: 'needs-attention',
      reasons: ['created empty, data is not migrated'],
      manual: ['dump and restore'],
    },
    {
      kind: 'compose',
      source_id: 'c1',
      source_name: 'stack',
      status: 'unsupported',
      reasons: ['multi-service'],
    },
  ],
}

function jsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

function renderCard() {
  const client = createTestQueryClient()
  return render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <PlatformImportCard />
      </QueryClientProvider>
    </AllI18n>,
  )
}

function fillConnect() {
  fireEvent.change(screen.getByLabelText('Source URL'), {
    target: { value: 'https://coolify.example.com' },
  })
  fireEvent.change(screen.getByLabelText('API token'), {
    target: { value: 'tok-fixture' },
  })
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('PlatformImportCard', () => {
  it('leaves the snapshot alone when a file cannot be read', async () => {
    const onChange = vi.fn()
    render(
      <AllI18n>
        <ImportPasteField
          source={importSource('nomad')}
          value=""
          onChange={onChange}
        />
      </AllI18n>,
    )
    const input = screen.getByLabelText('Or choose a file')
    for (const [file, message] of [
      [oversizedFile('big.json'), 'big.json is too large to read here.'],
      [unreadableFile('gone.json'), 'gone.json could not be read.'],
    ] as const) {
      fireEvent.change(input, { target: { files: [file] } })
      await screen.findByText(message)
    }
    expect(onChange).not.toHaveBeenCalled()
  })

  it('uses a password field for the token', () => {
    renderCard()
    expect(screen.getByLabelText('API token')).toHaveAttribute(
      'type',
      'password',
    )
  })

  it('shows the team field only for Vercel and sends it', async () => {
    const calls: Record<string, unknown>[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init: RequestInit) => {
        calls.push(JSON.parse(init.body as string) as Record<string, unknown>)
        return Promise.resolve(jsonResponse(discoverReport))
      }),
    )
    renderCard()
    expect(screen.queryByLabelText('Team ID (optional)')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Vercel' }))
    fireEvent.change(screen.getByLabelText('Access token'), {
      target: { value: 'tok-fixture' },
    })
    fireEvent.change(screen.getByLabelText('Team ID (optional)'), {
      target: { value: ' team_acme ' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Discover' }))
    await screen.findByText('Review what will be imported')
    expect(calls[0]?.team_id).toBe('team_acme')
    expect(calls[0]?.platform).toBe('vercel')
  })

  it('discovers, lets the operator deselect, applies only the selection, and clears the token', async () => {
    const calls: { url: string; body: Record<string, unknown> }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init: RequestInit) => {
        calls.push({
          url,
          body: JSON.parse(init.body as string) as Record<string, unknown>,
        })
        if (url.endsWith('/discover'))
          return Promise.resolve(jsonResponse(discoverReport))
        return Promise.resolve(
          jsonResponse({
            ...discoverReport,
            counts: { created: 1 },
            items: [{ ...discoverReport.items[0], status: 'created' }],
          }),
        )
      }),
    )
    renderCard()
    fillConnect()
    fireEvent.click(screen.getByRole('button', { name: 'Discover' }))

    expect(
      await screen.findByText('Review what will be imported'),
    ).toBeInTheDocument()
    expect(
      screen.getByText('created empty, data is not migrated'),
    ).toBeInTheDocument()
    expect(screen.getByText('Databases are created empty.')).toBeInTheDocument()
    expect(screen.getByLabelText('Import stack')).toHaveAttribute(
      'aria-disabled',
      'true',
    )
    expect(
      screen.getByRole('button', { name: 'Import 2 selected' }),
    ).toBeEnabled()

    fireEvent.click(screen.getByLabelText('Import main-db'))
    fireEvent.click(screen.getByRole('button', { name: 'Import 1 selected' }))

    expect(await screen.findByText('Import summary')).toBeInTheDocument()
    expect(calls[0]?.body.token).toBe('tok-fixture')
    expect(calls[1]?.url).toBe('/api/v1/imports/platform/apply')
    expect(calls[1]?.body.only).toEqual(['a1'])
    expect(screen.getByRole('link', { name: 'Open web' })).toBeInTheDocument()

    fireEvent.click(
      screen.getByRole('button', { name: 'Start another import' }),
    )
    expect(screen.getByLabelText('API token')).toHaveValue('')
  })

  it('shows the server error when discovery fails', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          jsonResponse(
            { error: 'reading the source platform: unauthorized' },
            502,
          ),
        ),
      ),
    )
    renderCard()
    fillConnect()
    fireEvent.click(screen.getByRole('button', { name: 'Discover' }))
    await waitFor(() =>
      expect(screen.getByText('Could not read the source')).toBeInTheDocument(),
    )
  })

  it('shows an empty state when the source has nothing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          jsonResponse({ platform: 'coolify', items: [], counts: {} }),
        ),
      ),
    )
    renderCard()
    fillConnect()
    fireEvent.click(screen.getByRole('button', { name: 'Discover' }))
    expect(
      await screen.findByText(/Nothing was found on the source/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Import 0 selected' }),
    ).toBeDisabled()
  })

  it('asks before undoing and keeps the journal on cancel', async () => {
    const urls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        urls.push(url)
        return Promise.resolve(
          jsonResponse({
            ...discoverReport,
            backups: {
              targets: [
                {
                  source_name: 's3',
                  name: 'offsite',
                  provider: 's3',
                  bucket: 'b',
                  state: 'created',
                  has_keys: true,
                },
              ],
              schedules: [],
            },
            journal: [{ kind: 'app', name: 'web-imported' }],
          }),
        )
      }),
    )
    renderCard()
    fillConnect()
    fireEvent.click(screen.getByRole('button', { name: 'Discover' }))
    fireEvent.click(
      await screen.findByRole('button', { name: 'Import 2 selected' }),
    )
    fireEvent.click(
      await screen.findByRole('button', { name: 'Undo 1 imported item' }),
    )
    expect(screen.getByText('app: web-imported')).toBeInTheDocument()
    expect(urls.some((u) => u.endsWith('/undo'))).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(
      await screen.findByRole('button', { name: 'Undo 1 imported item' }),
    ).toBeEnabled()
    expect(urls.some((u) => u.endsWith('/undo'))).toBe(false)
  })
})
