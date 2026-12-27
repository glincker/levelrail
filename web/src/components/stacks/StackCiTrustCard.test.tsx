import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import en from '../../locales/en/stacks.json'
import { StackCiTrustCard } from './StackCiTrustCard'
import { jsonResponse, renderWithProviders } from './stacksTestUtils'

const trust = {
  id: 't1',
  provider: 'github',
  repository: 'acme/shop',
  ref_pattern: 'refs/heads/main',
  environment: '',
  subject_pattern: 'repo:acme/shop:ref:refs/heads/main',
  verbs: ['plan'],
  created_by: 'ada',
  created_at: '2026-10-21T00:00:00Z',
}

describe('StackCiTrustCard', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows issuer and subject in full and asks before removing', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(jsonResponse({ trusts: [trust] })),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithProviders(<StackCiTrustCard name="shop" />)
    expect(await screen.findByText(trust.subject_pattern)).toBeTruthy()
    expect(
      screen.getAllByText('https://token.actions.githubusercontent.com'),
    ).not.toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: en.ciTrust.remove }))
    expect(screen.getByText(en.ciTrust.removeTitle)).toBeTruthy()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('offers a retry when the trusts cannot load', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(jsonResponse({}, 500)))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<StackCiTrustCard name="shop" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(2)
    })
  })

  it('warns on a wildcard subject', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse({ trusts: [] }))),
    )
    renderWithProviders(<StackCiTrustCard name="shop" />)
    fireEvent.change(screen.getByLabelText(en.ciTrust.subject), {
      target: { value: 'repo:acme/shop:*' },
    })
    expect(screen.getByText(en.ciTrust.wildcard)).toBeTruthy()
  })
})
