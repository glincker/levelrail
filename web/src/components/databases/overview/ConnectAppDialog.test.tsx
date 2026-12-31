import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../../locales/en/dbOverview.json'
import { ConnectAppDialog } from './ConnectAppDialog'

const can = vi.fn(() => true)
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can }),
}))
const offerRestart = vi.fn<(...args: unknown[]) => void>()
vi.mock('@/lib/offerRestart', () => ({
  offerRestart: (...args: unknown[]) => offerRestart(...args),
}))
vi.mock('../../../queries/apps', async (original) => ({
  ...(await original()),
  useAppListOptional: () => ({
    data: [{ name: 'web' }],
    isSuccess: true,
    isError: false,
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dbOverview'],
  resources: { en: { dbOverview: en } },
  interpolation: { escapeValue: false },
})

function show(engine?: string) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <ConnectAppDialog
          database="main"
          engine={engine}
          onOpenChange={vi.fn()}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

async function connectWeb() {
  await userEvent.click(screen.getByRole('combobox'))
  await userEvent.click(await screen.findByRole('option', { name: 'web' }))
  await userEvent.click(screen.getByRole('button', { name: 'Connect' }))
}

describe('ConnectAppDialog', () => {
  afterEach(() => {
    cleanup()
    can.mockReturnValue(true)
    offerRestart.mockReset()
    vi.unstubAllGlobals()
  })

  it('links the picked app once and offers a restart', async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ env_var: 'DATABASE_URL', field: 'url' }),
    })
    vi.stubGlobal('fetch', fetchMock)
    show()
    await connectWeb()
    await vi.waitFor(() => expect(offerRestart).toHaveBeenCalledTimes(1))
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/databases/main/links',
      expect.objectContaining({ method: 'POST' }),
    )
    expect(offerRestart.mock.calls[0]?.[1]).toBe('web')
  })

  it('preselects the only app', () => {
    show()
    expect(screen.getByRole('combobox')).toHaveTextContent('web')
    expect(screen.getByRole('button', { name: 'Connect' })).toBeEnabled()
  })

  it('suggests DATABASE_URL for a SQL database the app lacks it for', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({
        ok: true,
        json: () => Promise.resolve({ name: 'web' }),
      }),
    )
    show('postgres')
    await userEvent.click(
      await screen.findByRole('button', { name: 'Use DATABASE_URL' }),
    )
    expect(screen.getByRole('textbox')).toHaveValue('DATABASE_URL')
  })

  it('shows the server error', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({
        ok: false,
        status: 409,
        json: () => Promise.resolve({ error: 'variable already set' }),
        text: () => Promise.resolve('{"error":"variable already set"}'),
      }),
    )
    show()
    await connectWeb()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'variable already set',
    )
    expect(offerRestart).not.toHaveBeenCalled()
  })

  it('offers no connect without the ability', () => {
    can.mockReturnValue(false)
    show()
    expect(screen.queryByRole('combobox')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Connect' }),
    ).not.toBeInTheDocument()
  })
})
