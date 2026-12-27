import { render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/buildRecord.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { BuildRecordLine } from './BuildRecordLine'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'viewer', can: () => true }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['buildRecord'],
  defaultNS: 'buildRecord',
  resources: { en: { buildRecord: en } },
  interpolation: { escapeValue: false },
})

function mount(status: number, body: unknown) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response(JSON.stringify(body), { status })),
  )
  vi.stubGlobal('fetch', fetchMock)
  const view = render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <BuildRecordLine deployId="dep_1" runnerName="arm-1" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return { fetchMock, view }
}

describe('BuildRecordLine', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('names the runner and lists the signed record', async () => {
    mount(200, {
      id: 'r1',
      claims: { digest: 'sha256:abc' },
      signature: 'sig',
      key_id: 'key-1',
      created_at: '2026-01-01T00:00:00Z',
    })
    expect(await screen.findByText('Built on arm-1, signed')).toBeTruthy()
    expect(screen.getByText('sha256:abc')).toBeTruthy()
    expect(screen.getByText('key-1')).toBeTruthy()
  })

  it('renders nothing when there is no record', async () => {
    const { fetchMock, view } = mount(404, { error: 'build record not found' })
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    await waitFor(() => expect(view.container.textContent).toBe(''))
  })
})
