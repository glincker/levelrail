import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import clustersEn from '../../locales/en/clusters.json'
import commonEn from '../../locales/en/common.json'
import { ConnectClusterForm } from './ConnectClusterForm'
import { recommendRoute } from '../../lib/clusterGuide'
import { createTestQueryClient } from '@/test/testQueryClient'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'clusters'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, clusters: clustersEn } },
  interpolation: { escapeValue: false },
})

function stubSettings(eks: boolean) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            settings: [
              { key: 'k8s.eks_enabled', value: eks },
              { key: 'k8s.gke_enabled', value: eks },
              { key: 'k8s.aks_enabled', value: eks },
            ],
            restart: {},
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    ),
  )
}

function wrap(node: ReactNode) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>{node}</I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('recommendRoute', () => {
  it('picks a path from the two answers', () => {
    expect(recommendRoute('unsure', 'unsure')).toBeNull()
    expect(recommendRoute('yes', 'no')).toBe('reachable')
    expect(recommendRoute('yes', 'yes')).toBe('local')
    expect(recommendRoute('no', 'no')).toBe('firewalled')
  })
})

describe('ConnectGuide', () => {
  it('recommends from answers and opens the form for a local cluster', async () => {
    stubSettings(false)
    const user = userEvent.setup()
    wrap(<ConnectClusterForm existing={[]} startWithGuide />)

    const [, localYes] = screen.getAllByRole('radio', { name: 'Yes' })
    if (!localYes) throw new Error('missing radio')
    await user.click(localYes)
    expect(screen.getByRole('status')).toHaveTextContent('Recommended for you')
    await user.click(
      screen.getByRole('button', { name: /A local cluster on this machine/ }),
    )
    await user.click(screen.getByRole('button', { name: 'Continue' }))
    expect(
      screen.getByRole('checkbox', { name: /local or private address/ }),
    ).toBeChecked()
  })

  it('offers no control for coming soon paths and gates EKS on the setting', async () => {
    stubSettings(false)
    const user = userEvent.setup()
    wrap(<ConnectClusterForm existing={[]} startWithGuide />)

    await user.click(screen.getByRole('button', { name: /Behind a firewall/ }))
    expect(screen.queryByRole('button', { name: 'Continue' })).toBeNull()
    await user.click(screen.getByRole('button', { name: /Amazon EKS/ }))
    expect(
      await screen.findByText(/k8s\.eks_enabled to use EKS/),
    ).toBeInTheDocument()
    expect(screen.getByText(/Amazon EKS: Turn on in settings/)).toBeVisible()
    expect(screen.getByText(/Google GKE: Turn on in settings/)).toBeVisible()
    expect(screen.getByText(/k8s\.gke_enabled to use GKE/)).toBeInTheDocument()
    expect(screen.getByText(/Azure AKS: Turn on in settings/)).toBeVisible()
    expect(screen.getByText(/k8s\.aks_enabled to use AKS/)).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Use Azure AKS form' }),
    ).toBeNull()
  })

  it('marks EKS available when the setting is on', async () => {
    stubSettings(true)
    const user = userEvent.setup()
    wrap(<ConnectClusterForm existing={[]} startWithGuide />)
    await user.click(screen.getByRole('button', { name: /Amazon EKS/ }))
    expect(await screen.findByText(/Amazon EKS: Available/)).toBeVisible()
    expect(screen.getByText(/Google GKE: Available/)).toBeVisible()
    await user.click(
      screen.getByRole('button', { name: 'Use Google GKE form' }),
    )
    expect(
      screen.getByRole('form', { name: 'Connect a Google GKE cluster' }),
    ).toBeVisible()
  })

  it('marks AKS available when its setting is on and opens the AKS form', async () => {
    stubSettings(true)
    const user = userEvent.setup()
    wrap(<ConnectClusterForm existing={[]} startWithGuide />)
    await user.click(screen.getByRole('button', { name: /Azure AKS/ }))
    expect(await screen.findByText(/Azure AKS: Available/)).toBeVisible()
    expect(screen.queryByText(/k8s\.aks_enabled to use AKS/)).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Use Azure AKS form' }))
    expect(
      screen.getByRole('form', { name: 'Connect an Azure AKS cluster' }),
    ).toBeVisible()
  })
})
