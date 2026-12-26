// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import { SharedEnvMoveImpact } from './SharedEnvMoveImpact'
import { renderWithProviders } from './environments/environmentsTestUtils'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('SharedEnvMoveImpact', () => {
  it('lists changed names and never a value', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        const body = url.includes('/environments/prod/')
          ? [{ key: 'NEW', value: 'hidden-value', secret: false }]
          : [{ key: 'OLD', value: 'other-value', secret: false }]
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    renderWithProviders(
      <SharedEnvMoveImpact
        before={[{ scope: 'environment', id: 'dev' }]}
        after={[{ scope: 'environment', id: 'prod' }]}
      />,
    )
    expect(await screen.findByText('NEW')).toBeInTheDocument()
    expect(screen.getByText('OLD')).toBeInTheDocument()
    expect(screen.queryByText(/-value/)).not.toBeInTheDocument()
  })
})
