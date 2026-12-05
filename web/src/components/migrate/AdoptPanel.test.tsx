import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { AdoptPanel } from './AdoptPanel'

const report = {
  managed_excluded: 1,
  candidates: [
    {
      id: 'container:job',
      name: 'job',
      kind: 'unknown',
      containers: [
        {
          id: 'a',
          name: 'job',
          image: 'busybox:1',
          state: 'exited',
          kind: 'unknown',
          ports: [],
          mounts: [],
          networks: [],
          restart_policy: 'no',
          env: [{ name: 'API_TOKEN', secret: true }],
        },
      ],
      would_create: [],
      cannot_carry: [],
      risks: [],
      unknowns: [{ code: 'no_ports', subject: 'job', message: 'fallback' }],
    },
  ],
}

describe('AdoptPanel', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows an unknown workload as unknown and creating nothing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify(report)))),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AdoptPanel />
      </QueryClientProvider>,
    )
    expect(await screen.findByText('Unknown')).toBeInTheDocument()
    expect(
      screen.getByText(/the workload could not be identified/),
    ).toBeInTheDocument()
    expect(screen.getByText(/API_TOKEN/)).toBeInTheDocument()
  })
})
