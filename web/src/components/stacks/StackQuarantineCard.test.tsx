import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/stackQuarantine.json'
import { StackQuarantineCard } from './StackQuarantineCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['stackQuarantine'],
  resources: { en: { stackQuarantine: en } },
  interpolation: { escapeValue: false },
})

const row = {
  id: 7,
  account: 'aws-prod',
  reason: 'fence mismatch',
  fence: 2,
  created_at: '2026-10-21T00:00:00Z',
}

describe('StackQuarantineCard', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('releases only after the stack name is typed', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(
          JSON.stringify(init?.method === 'POST' ? {} : { quarantine: [row] }),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <StackQuarantineCard name="shop" />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: en.release }))
    const submit = screen
      .getAllByRole('button', { name: en.release, hidden: true })
      .find((b) => b.getAttribute('type') === 'submit')
    expect(submit).toBeDisabled()
    fireEvent.change(screen.getByLabelText(en.confirmLabel), {
      target: { value: 'shop' },
    })
    fireEvent.click(submit!)
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/stacks/shop/cloud-state/quarantine/7/resolve',
        expect.objectContaining({
          method: 'POST',
          body: JSON.stringify({ confirm: 'shop' }),
        }),
      )
    })
  })
})
