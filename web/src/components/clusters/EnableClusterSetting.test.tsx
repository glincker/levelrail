import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import clustersEn from '../../locales/en/clusters.json'
import { EnableClusterSetting } from './EnableClusterSetting'

const isRoot = vi.hoisted(() => vi.fn())
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: isRoot }))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['clusters'],
  defaultNS: 'clusters',
  resources: { en: { clusters: clustersEn } },
  interpolation: { escapeValue: false },
})

function renderIt() {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <EnableClusterSetting setting="k8s.eks_enabled" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('EnableClusterSetting', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('is hidden from a non-root user', () => {
    isRoot.mockReturnValue(false)
    renderIt()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('turns the setting on', async () => {
    isRoot.mockReturnValue(true)
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      void url
      void init
      return Promise.resolve(new Response('{}', { status: 200 }))
    })
    vi.stubGlobal('fetch', fetchMock)
    renderIt()
    await userEvent.click(screen.getByRole('button', { name: 'Turn on' }))
    expect(await screen.findByRole('status')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/settings/runtime/k8s.eks_enabled',
      expect.objectContaining({ method: 'PUT' }),
    )
  })
})
