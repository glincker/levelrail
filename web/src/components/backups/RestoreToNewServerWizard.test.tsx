import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'
import { RestoreToNewServerWizard } from './RestoreToNewServerWizard'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
  }
})

function failingFetch() {
  return vi.fn(() =>
    Promise.resolve(Response.json({ error: 'boom' }, { status: 500 })),
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RestoreToNewServerWizard', () => {
  it('offers to run again when an item failed', async () => {
    vi.stubGlobal('fetch', failingFetch())
    window.sessionStorage.setItem(
      'levelrail.restoreRun',
      JSON.stringify({
        app: 'web',
        node_id: 'n2',
        items: [{ kind: 'volume', source: 'data', status: 'failed' }],
      }),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <RestoreToNewServerWizard
            apps={['web']}
            open
            onOpenChange={() => {}}
          />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      await screen.findByRole('button', { name: /Run again/ }),
    ).toBeInTheDocument()
    window.sessionStorage.clear()
  })

  it('offers a retry when the server list fails to load', async () => {
    vi.stubGlobal('fetch', failingFetch())
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <RestoreToNewServerWizard
            apps={['web']}
            open
            onOpenChange={() => {}}
          />
        </QueryClientProvider>
      </AllI18n>,
    )

    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })
})
