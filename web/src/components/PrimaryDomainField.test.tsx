import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { IngressSettings } from '../queries/domains'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { PrimaryDomainField } from './PrimaryDomainField'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('PrimaryDomainField', () => {
  it('shows a retry when the DNS check fails to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
        ),
      ),
    )
    renderWithQueryI18n(
      <PrimaryDomainField
        id="d"
        value="app.example.com"
        onChange={() => {}}
        onBlur={() => {}}
        settings={{} as IngressSettings}
        invalid={false}
      />,
    )
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })
})
