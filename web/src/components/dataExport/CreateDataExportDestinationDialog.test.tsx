import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import dataExportEn from '../../locales/en/dataExport.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { CreateDataExportDestinationDialog } from './CreateDataExportDestinationDialog'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dataExport'],
  defaultNS: 'dataExport',
  resources: { en: { dataExport: dataExportEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.unstubAllGlobals())

function stubPost() {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(JSON.stringify({ id: 'x', name: 'logs-loki' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function postedBody(fetchMock: ReturnType<typeof stubPost>) {
  const calls = fetchMock.mock.calls as unknown as [string, RequestInit][]
  const post = calls.find((c) => c[1]?.method === 'POST')
  return JSON.parse(post?.[1]?.body as string) as Record<string, unknown>
}

function renderDialog(initialKind?: 'logs_loki') {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <CreateDataExportDestinationDialog
          open
          onOpenChange={() => undefined}
          initialKind={initialKind}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('CreateDataExportDestinationDialog', () => {
  it('goes from the gallery to a type form with advanced collapsed', async () => {
    renderDialog()
    await userEvent.click(screen.getByRole('button', { name: /Logs to Loki/ }))
    expect(screen.getByLabelText('Endpoint')).toBeInTheDocument()
    expect(screen.getByLabelText('Tenant ID (optional)')).toBeInTheDocument()
    expect(screen.getByLabelText('Name')).toHaveValue('logs-loki')
    expect(screen.getByRole('button', { name: 'Customize' })).toHaveAttribute(
      'aria-expanded',
      'false',
    )
  })

  it('opens straight on the form for a deep link', () => {
    renderDialog('logs_loki')
    expect(screen.getByLabelText('Endpoint')).toBeInTheDocument()
  })

  it('preselects the recommended preset and submits without Customize', async () => {
    const fetchMock = stubPost()
    renderDialog('logs_loki')
    expect(screen.getByRole('radio', { name: /Everything/ })).toBeChecked()
    await userEvent.type(screen.getByLabelText('Endpoint'), 'https://loki.test')
    await userEvent.click(
      screen.getByRole('button', { name: /Create destination/ }),
    )
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(postedBody(fetchMock)).not.toHaveProperty('min_level')
  })

  it('another preset changes the payload and fills Customize', async () => {
    const fetchMock = stubPost()
    renderDialog('logs_loki')
    await userEvent.click(screen.getByRole('radio', { name: /Errors only/ }))
    await userEvent.type(screen.getByLabelText('Endpoint'), 'https://loki.test')
    await userEvent.click(screen.getByRole('button', { name: 'Customize' }))
    expect(screen.getByRole('combobox', { name: /level/i })).toHaveTextContent(
      'Errors only',
    )
    await userEvent.click(
      screen.getByRole('button', { name: /Create destination/ }),
    )
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(postedBody(fetchMock)).toMatchObject({ min_level: 'error' })
  })
})
