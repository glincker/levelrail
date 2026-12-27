import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import pipelinesEn from '../locales/en/pipelines.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { PipelineRunDetail } from './PipelineRunDetail'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
  useNavigate: () => vi.fn(),
}))
vi.mock('../hooks/usePipelineRunEvents', () => ({
  usePipelineRunEvents: () => undefined,
}))
vi.mock('../lib/pipelineRunEvents', () => ({
  withLiveStatus: (run: unknown) => run,
}))

void i18next.use(initReactI18next).init({
  lng: 'en',
  ns: ['pipelines'],
  resources: { en: { pipelines: pipelinesEn } },
  interpolation: { escapeValue: false },
})

const run = {
  id: 'r1',
  pipeline_id: 'p1',
  pipeline_name: 'release',
  app: 'web',
  number: 7,
  trigger: 'manual',
  status: 'running',
  created_at: '2026-10-16T10:00:00Z',
  jobs: [],
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('PipelineRunDetail cancel', () => {
  it('cancels the run only after confirming', async () => {
    const fetchMock = vi.fn<
      (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
    >(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve(run),
      } as unknown as Response),
    )
    vi.stubGlobal('fetch', fetchMock)
    const posted = () =>
      fetchMock.mock.calls.filter((c) => c[1]?.method === 'POST')
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <PipelineRunDetail app="web" runId="r1" onPick={vi.fn()} />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    expect(posted()).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Cancel run' }))
    await waitFor(() => expect(posted()).toHaveLength(1))
  })
})
