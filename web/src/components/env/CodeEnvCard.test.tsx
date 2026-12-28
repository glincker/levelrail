import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { CodeEnvCard } from './CodeEnvCard'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('CodeEnvCard', () => {
  it('scans, then removes an unused variable', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            url.endsWith('/code-scan')
              ? {
                  commit: 'abc',
                  files: 1,
                  truncated: false,
                  missing: [],
                  unused: [{ key: 'OLD', kind: 'plain' }],
                }
              : {},
          ),
          { headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<CodeEnvCard appName="web" />)
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'Scan the code' }))
    await user.click(await screen.findByRole('button', { name: 'Remove' }))
    expect(fetchMock).toHaveBeenLastCalledWith(
      '/api/v1/apps/web/env',
      expect.objectContaining({ body: '{"unset":["OLD"]}' }),
    )
  })
})
