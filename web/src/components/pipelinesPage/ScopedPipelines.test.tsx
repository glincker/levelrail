import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import pipelinesEn from '../../locales/en/pipelines.json'
import { ScopedPipelines } from './ScopedPipelines'
import { createTestQueryClient } from '@/test/testQueryClient'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['pipelines', 'common'],
  defaultNS: 'pipelines',
  resources: { en: { pipelines: pipelinesEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

describe('ScopedPipelines load error', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows Retry and recovers, never the empty text first', async () => {
    let failing = true
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: !failing,
          status: failing ? 500 : 200,
          json: () => Promise.resolve(failing ? { error: 'boom' } : []),
        } as unknown as Response),
      ),
    )
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <ScopedPipelines
          owners={[{ kind: 'instance' }]}
          projects={[]}
          showRuns={false}
          onOpenRun={vi.fn()}
        />
      </QueryClientProvider>,
    )

    const retry = await screen.findByRole('button', { name: 'Retry' })
    expect(screen.queryByText(pipelinesEn.page.noShared)).toBeNull()
    failing = false
    await user.click(retry)
    expect(
      await screen.findByText(pipelinesEn.page.noShared),
    ).toBeInTheDocument()
  })
})
