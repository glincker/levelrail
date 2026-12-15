import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import getStartedEn from '../../locales/en/getStarted.json'
import { SampleTemplateCard } from './SampleTemplateCard'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    params,
  }: {
    children: ReactNode
    to: string
    params?: { name: string }
  }) => <a href={params ? to.replace('$name', params.name) : to}>{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['getStarted'],
  defaultNS: 'getStarted',
  resources: { en: { getStarted: getStartedEn } },
  interpolation: { escapeValue: false },
})

function json(body: unknown) {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })
}

function setup(apps: { name: string; template_id?: string }[]) {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
    if (init?.method === 'POST') return Promise.resolve(json({}))
    return Promise.resolve(json(apps))
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <SampleTemplateCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return fetchMock
}

describe('SampleTemplateCard', () => {
  it('installs the sample template on click', async () => {
    const fetchMock = setup([])
    fireEvent.click(
      await screen.findByRole('button', { name: 'Deploy sample app' }),
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/service-templates/bentopdf/install',
        expect.objectContaining({ method: 'POST' }),
      )
    })
    expect(
      await screen.findByRole('link', { name: 'Open sample app' }),
    ).toBeTruthy()
  })

  it('offers to open the app when it already exists', async () => {
    // Installs get a generated name; the card finds the app by template id.
    setup([{ name: 'bentopdf-na1kq-bentopdf', template_id: 'bentopdf' }])
    const link = await screen.findByRole('link', { name: 'Open sample app' })
    expect(link.getAttribute('href')).toBe('/apps/bentopdf-na1kq-bentopdf')
    expect(
      screen.queryByRole('button', { name: 'Deploy sample app' }),
    ).toBeNull()
  })
})
