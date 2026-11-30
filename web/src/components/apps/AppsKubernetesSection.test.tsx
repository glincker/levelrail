import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import clustersEn from '../../locales/en/clusters.json'
import { AppsKubernetesSection } from './AppsKubernetesSection'
import { splitClusterApps } from '../../lib/k8sTarget'
import type { AppListEntry } from '../../types/appDetail'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      to,
      ...rest
    }: {
      children?: ReactNode
      to?: string
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a href={to} {...rest}>
        {children}
      </a>
    ),
  }
})

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['clusters'],
  defaultNS: 'clusters',
  resources: { en: { clusters: clustersEn } },
  interpolation: { escapeValue: false },
})

function app(name: string, target?: AppListEntry['target']): AppListEntry {
  return {
    name,
    image: 'nginx',
    port: 80,
    domains: [],
    status: { label: 'Stopped', variant: 'muted' },
    target,
  } as unknown as AppListEntry
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('splitClusterApps', () => {
  it('separates apps that carry a cluster target', () => {
    const k = app('k', { kind: 'kubernetes', cluster: 'c1', namespace: 'ns' })
    const { local, cluster } = splitClusterApps([app('a'), k])
    expect(local.map((a) => a.name)).toEqual(['a'])
    expect(cluster).toEqual([k])
  })
})

describe('AppsKubernetesSection', () => {
  it('shows the cluster badge and the live cluster status, not the local one', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              app: 'k',
              namespace: 'ns',
              found: true,
              ready: true,
              replicas: 2,
              ready_replicas: 2,
              updated_replicas: 2,
              conditions: [],
              pods: [],
            }),
            { status: 200 },
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={i18n}>
          <AppsKubernetesSection
            apps={[
              app('k', { kind: 'kubernetes', cluster: 'c1', namespace: 'ns' }),
            ]}
          />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(
      screen.getByRole('heading', { name: /Kubernetes/ }),
    ).toBeInTheDocument()
    expect(screen.getByText('c1')).toBeInTheDocument()
    expect(await screen.findByText('Ready 2/2')).toBeInTheDocument()
    expect(screen.queryByText('Stopped')).not.toBeInTheDocument()
  })
})
