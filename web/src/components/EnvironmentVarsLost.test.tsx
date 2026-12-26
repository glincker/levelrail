// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen } from '@testing-library/react'
import { EnvironmentVarsLost } from './EnvironmentVarsLost'
import { renderWithProviders } from './environments/environmentsTestUtils'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('EnvironmentVarsLost', () => {
  it('names the variables that go with the environment, without values', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify([
              { key: 'API_URL', value: 'hidden-value', secret: false },
              { key: 'TOKEN', value: '', secret: true },
            ]),
          ),
        ),
      ),
    )
    renderWithProviders(<EnvironmentVarsLost id="e1" />)
    expect(await screen.findByText('API_URL, TOKEN')).toBeInTheDocument()
    expect(screen.queryByText(/hidden-value/)).not.toBeInTheDocument()
  })
})
