import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { ComposeStack, ComposeStackService } from '../../types/compose'
import { TemplateDeployProgress } from './TemplateDeployProgress'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))

function svc(
  key: string,
  ready: ComposeStackService['ready'],
  reason?: string,
): ComposeStackService {
  return { key, name: `s-${key}`, image: 'i', replicas: 1, ready, reason }
}

function renderWith(
  phase: ComposeStack['phase'],
  services: ComposeStackService[],
) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ app_id: 's', phase, services })),
      ),
    ),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AllI18n>
        <TemplateDeployProgress appId="s" onNavigate={() => {}} />
      </AllI18n>
    </QueryClientProvider>,
  )
}

describe('TemplateDeployProgress', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('counts ready services while starting', async () => {
    renderWith('progressing', [svc('web', 'True'), svc('db', 'Unknown')])
    expect(
      await screen.findByText('Starting: 1 of 2 services ready'),
    ).toBeInTheDocument()
  })

  it('says ready when the stack runs', async () => {
    renderWith('running', [svc('web', 'True')])
    expect(
      await screen.findByText('Ready: all services are running'),
    ).toBeInTheDocument()
  })

  it('names the failed service and links its logs', async () => {
    renderWith('degraded', [
      svc('web', 'True'),
      svc('db', 'False', 'CrashLoop'),
    ])
    expect(
      await screen.findByText('db failed to start: CrashLoop'),
    ).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'View logs' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Restart' })).toBeInTheDocument()
  })

  it('holds back ready until the address answers', async () => {
    renderWith('running', [{ ...svc('web', 'True'), domains: ['w.test'] }])
    expect(
      await screen.findByText(/Still starting: waiting for the address/),
    ).toBeInTheDocument()
    expect(screen.queryByText(/Ready:/)).not.toBeInTheDocument()
  })
})
