import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { DeployDetailI18n } from '../test/deployDetailI18n'
import { renderWithQuery } from '../test/renderWithQuery'
import type { DeployAttempt } from '../types/deployAttempt'
import { DeployHeader } from './DeployHeader'

// No <RouterProvider> is mounted, so Link and useNavigate are stubbed.
vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => vi.fn(),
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
vi.mock('../queries/deployControl', () => ({
  useRollbackToDeploy: () => ({ isPending: false, mutate: vi.fn() }),
  useCancelDeploy: () => ({ isPending: false, mutate: vi.fn() }),
}))

const attempt: DeployAttempt = {
  id: 'dep_3',
  service_name: 'web',
  image: 'web:3',
  status: 'failed',
  started_at: '2026-09-24T10:00:00Z',
}

function renderHeader(a: DeployAttempt) {
  renderWithQuery(
    <DeployDetailI18n>
      <DeployHeader
        appName="web"
        attempt={a}
        outcome="failed"
        failedStage="readiness"
        isLive={false}
      />
    </DeployDetailI18n>,
  )
}

describe('DeployHeader chain position', () => {
  it('names the attempt number when the deploy is part of a chain', () => {
    renderHeader({ ...attempt, rerun_of: 'dep_2', chain_position: 3 })
    expect(screen.getByText('Attempt 3 of this chain')).toBeTruthy()
  })

  it.each([undefined, 1])('stays quiet for chain position %s', (position) => {
    renderHeader({ ...attempt, chain_position: position })
    expect(screen.queryByText(/of this chain/)).toBeNull()
  })
})

describe('DeployHeader actions', () => {
  it.each<DeployAttempt['status']>(['running', 'queued'])(
    'offers Cancel build while %s',
    (status) => {
      renderHeader({ ...attempt, status })
      expect(screen.getByRole('button', { name: /cancel build/i })).toBeTruthy()
    },
  )

  it.each<DeployAttempt['status']>(['succeeded', 'failed'])(
    'hides Cancel build once %s',
    (status) => {
      renderHeader({ ...attempt, status })
      expect(screen.queryByRole('button', { name: /cancel build/i })).toBeNull()
    },
  )

  it('leaves the log download to the logs card', () => {
    renderHeader(attempt)
    expect(screen.queryByRole('link', { name: /download/i })).toBeNull()
  })
})

describe('DeployHeader result', () => {
  it('leads with where it failed and names the image below', () => {
    renderHeader({ ...attempt, image: 'docker.io/library/nginx:alpine' })
    expect(
      screen.getByRole('heading', { level: 1, name: 'Failed at Readiness' }),
    ).toBeTruthy()
    expect(screen.getByText('nginx:alpine')).toBeTruthy()
  })
})
