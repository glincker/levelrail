import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import clustersEn from '../../locales/en/clusters.json'
import commonEn from '../../locales/en/common.json'
import { OtherWorkloadsCard } from './OtherWorkloadsCard'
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

function wrap(node: ReactNode) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>{node}</I18nextProvider>
    </QueryClientProvider>,
  )
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

const namespaces = {
  namespaces: [
    { name: 'shop', phase: 'Active' },
    { name: 'kube-system', phase: 'Active' },
  ],
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('OtherWorkloadsCard', () => {
  it('lists workloads, loads more with the continue token and filters by namespace', async () => {
    const fetchMock = vi.fn((url: string) => {
      if (url.endsWith('/namespaces')) return Promise.resolve(json(namespaces))
      if (url.includes('continue=tok1')) {
        return Promise.resolve(
          json({
            workloads: [
              {
                name: 'dns',
                namespace: 'kube-system',
                image: 'coredns:1',
                extra_containers: 0,
                ready_replicas: 1,
                desired_replicas: 1,
              },
            ],
            truncated: false,
            continue: '',
          }),
        )
      }
      return Promise.resolve(
        json({
          workloads: [
            {
              name: 'web',
              namespace: 'shop',
              image: 'nginx:1',
              extra_containers: 2,
              ready_replicas: 2,
              desired_replicas: 3,
            },
          ],
          truncated: true,
          continue: 'tok1',
        }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    wrap(<OtherWorkloadsCard name="lab" />)

    expect(await screen.findByText('web')).toBeInTheDocument()
    expect(screen.getByText('nginx:1')).toBeInTheDocument()
    expect(screen.getByText('+2')).toBeInTheDocument()
    expect(screen.getByText('2/3')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /adopt|manage/i })).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: 'Load more' }))
    expect(await screen.findByText('dns')).toBeInTheDocument()
    expect(screen.getByText('web')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Load more' })).toBeNull()

    await screen.findByRole('option', { name: 'shop' })
    fireEvent.change(screen.getByLabelText('Namespace'), {
      target: { value: 'shop' },
    })
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([u]) =>
          u.endsWith('/api/v1/clusters/lab/workloads?namespace=shop'),
        ),
      ).toBe(true)
    })
  })

  it('shows the empty state', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.endsWith('/namespaces')
            ? json(namespaces)
            : json({ workloads: [], truncated: false, continue: '' }),
        ),
      ),
    )
    wrap(<OtherWorkloadsCard name="lab" />)
    expect(
      await screen.findByText('No other workloads found.'),
    ).toBeInTheDocument()
  })

  it('shows the error state', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.endsWith('/namespaces')
            ? json(namespaces)
            : json({ error: 'the cluster refused the stored credential' }, 502),
        ),
      ),
    )
    wrap(<OtherWorkloadsCard name="lab" />)
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'the cluster refused the stored credential',
    )
  })
})
