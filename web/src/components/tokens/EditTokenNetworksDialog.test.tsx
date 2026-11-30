import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EditTokenNetworksDialog } from './EditTokenNetworksDialog'
import networksEn from '../../locales/en/tokenNetworks.json'
import commonEn from '../../locales/en/common.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { TokenResource } from '../../types/token'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['tokenNetworks', 'common'],
  defaultNS: 'tokenNetworks',
  resources: { en: { tokenNetworks: networksEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

const TOKEN: TokenResource = {
  id: 't1',
  name: 'ci',
  abilities: ['read'],
  created_at: '2026-11-01T00:00:00Z',
  allowed_networks: ['10.0.0.0/8'],
}

function renderDialog() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <EditTokenNetworksDialog token={TOKEN} open onOpenChange={() => {}} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('EditTokenNetworksDialog', () => {
  it('prefills the current limit and blocks save on a bad entry', async () => {
    const user = userEvent.setup()
    renderDialog()
    const field = screen.getByLabelText('Allowed networks')
    expect(field).toHaveValue('10.0.0.0/8')
    const save = screen.getByRole('button', { name: 'Save' })
    expect(save).toBeDisabled()
    await user.type(field, ', 10.0.0.300')
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Not a valid address or CIDR: 10.0.0.300',
    )
    expect(save).toBeDisabled()
  })

  it('sends the cleaned list to the networks endpoint', async () => {
    const calls: { url: string; method?: string; body?: string }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push({
          url,
          method: init?.method,
          body: typeof init?.body === 'string' ? init.body : '',
        })
        return Promise.resolve(
          new Response(
            JSON.stringify({ allowed_networks: ['10.0.0.0/8', '192.0.2.1'] }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          ),
        )
      }),
    )
    const user = userEvent.setup()
    renderDialog()
    await user.type(screen.getByLabelText('Allowed networks'), ' 192.0.2.1')
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(calls[0]).toMatchObject({
        url: '/api/v1/auth/tokens/t1/networks',
        method: 'PUT',
      })
    })
    expect(JSON.parse(calls[0]?.body ?? '')).toEqual({
      allowed_networks: ['10.0.0.0/8', '192.0.2.1'],
    })
  })
})
