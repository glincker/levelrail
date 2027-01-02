import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import pipelinesEn from '../locales/en/pipelines.json'
import { PipelineRunsTable } from './PipelineRunsTable'
import { createTestQueryClient } from '@/test/testQueryClient'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['pipelines'],
  defaultNS: 'pipelines',
  resources: { en: { pipelines: pipelinesEn } },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))

const runs = [
  {
    id: 'r1',
    pipeline_id: 'p1',
    pipeline_name: 'ci',
    number: 1,
    status: 'succeeded',
    trigger: 'push',
    created_at: '2026-08-15T03:00:00Z',
  },
]

describe('PipelineRunsTable', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('says when the status filter hides every run', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () => Promise.resolve(runs),
        } as unknown as Response),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <PipelineRunsTable appName="web" />
      </QueryClientProvider>,
    )

    await userEvent.click(await screen.findByRole('button', { name: 'Failed' }))

    expect(screen.getByText('No runs match this filter.')).toBeInTheDocument()
  })

  it('loads more runs by raising the limit', async () => {
    const many = Array.from({ length: 50 }, (_, i) => ({
      ...runs[0],
      id: `r${i}`,
      number: i,
    }))
    const fetch = vi.fn<typeof globalThis.fetch>(() =>
      Promise.resolve(new Response(JSON.stringify(many))),
    )
    vi.stubGlobal('fetch', fetch)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <PipelineRunsTable appName="web" />
      </QueryClientProvider>,
    )

    await userEvent.click(
      await screen.findByRole('button', { name: 'Load more' }),
    )

    expect(fetch.mock.calls.at(-1)?.[0]).toContain('limit=100')
  })
})
