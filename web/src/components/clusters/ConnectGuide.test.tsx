import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import clustersEn from '../../locales/en/clusters.json'
import commonEn from '../../locales/en/common.json'
import { ConnectClusterForm } from './ConnectClusterForm'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/x">{children}</a>,
}))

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

describe('ConnectGuide chooser', () => {
  it('lists the five paths and recommends the generic one', () => {
    stubSettings(true)
    wrap(<ConnectClusterForm existing={[]} startWithGuide />)
    expect(screen.getByText('Where does your cluster run?')).toBeVisible()
    for (const name of [
      /Amazon EKS/,
      /Google GKE/,
      /Azure AKS/,
      /Any cluster/,
      /Homelab or behind a firewall/,
    ]) {
      expect(screen.getByRole('button', { name })).toBeVisible()
    }
    expect(
      screen.getByRole('button', { name: /Any cluster.*Recommended/ }),
    ).toBeVisible()
  })

  it('opens the matching form with its numbered steps', async () => {
    stubSettings(true)
    const user = userEvent.setup()
    wrap(<ConnectClusterForm existing={[]} startWithGuide />)
    await user.click(screen.getByRole('button', { name: /Amazon EKS/ }))
    expect(
      screen.getByRole('form', { name: 'Connect an Amazon EKS cluster' }),
    ).toBeVisible()
    expect(screen.getByText('Get the API server URL.')).toBeVisible()
    expect(document.body).toHaveTextContent(
      'aws eks describe-cluster --name NAME --query cluster.endpoint',
    )
    expect(screen.getByText('Minimum permissions')).toBeVisible()
    expect(screen.getByText('What happens next')).toBeVisible()
  })

  it('opens the kubeconfig form for any cluster and the agent form for a homelab', async () => {
    stubSettings(false)
    const user = userEvent.setup()
    wrap(<ConnectClusterForm existing={[]} startWithGuide />)
    await user.click(screen.getByRole('button', { name: /Any cluster/ }))
    expect(
      screen.getByLabelText('Kubeconfig', { selector: 'textarea' }),
    ).toBeVisible()
    await user.click(
      screen.getByRole('button', { name: 'Choose how to connect' }),
    )
    await user.click(
      screen.getByRole('button', { name: /Homelab or behind a firewall/ }),
    )
    expect(
      screen.getByRole('radio', { name: 'Behind a firewall' }),
    ).toBeChecked()
  })

  it('flags a provider that is turned off', () => {
    stubSettings(false)
    wrap(<ConnectClusterForm existing={[]} startWithGuide />)
    return waitFor(() => {
      expect(screen.getAllByText('Turn on in settings').length).toBeGreaterThan(
        0,
      )
    })
  })
})
