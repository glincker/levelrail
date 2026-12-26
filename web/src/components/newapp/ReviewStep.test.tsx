import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { Suspense } from 'react'
import { I18nextProvider } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18n from '../../i18n'
import type { ImportAnalysis } from '../../queries/importAnalyze'
import type { NewAppEdits } from '../../lib/newApp'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))
vi.mock('../projects/CreateProjectSelect', () => ({
  CreateProjectSelect: () => null,
}))
vi.mock('../../lib/newApp', () => ({
  plannedChanges: () => [],
  missingRequiredEnv: () => [],
}))

import { ReviewStep } from './ReviewStep'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ReviewStep address', () => {
  it('names the automatic address instead of saying there is no domain', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({ current: { apps_base_domain: 'apps.test' } }),
            { status: 200 },
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <Suspense fallback={null}>
            <ReviewStep
              analysis={
                { stack: { runtime: 'node' } } as unknown as ImportAnalysis
              }
              edits={
                {
                  name: 'web',
                  domain: '',
                  databases: [],
                  projectId: '',
                } as unknown as NewAppEdits
              }
              deploying={false}
              failure={null}
              onBack={vi.fn()}
              onDeploy={vi.fn()}
              onProject={vi.fn()}
            />
          </Suspense>
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(await screen.findByText(/web\.apps\.test/)).toBeInTheDocument()
    expect(screen.queryByText(/no domain/)).not.toBeInTheDocument()
  })
})
