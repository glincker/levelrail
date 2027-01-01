import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { DeployDetailI18n } from '../test/deployDetailI18n'
import { renderWithQuery } from '../test/renderWithQuery'
import type { DeployAttempt } from '../types/deployAttempt'
import { DeployHeader } from './DeployHeader'

const undo = vi.hoisted(() => ({ ready: true }))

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
vi.mock('../queries/apps', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../queries/apps')>()
  return {
    ...actual,
    appDetailQueryOptions: (name: string) => ({
      queryKey: ['instant-undo-test', name, undo.ready],
      queryFn: () => Promise.resolve({ instant_undo: { ready: undo.ready } }),
    }),
  }
})

const attempt: DeployAttempt = {
  id: 'dep_3',
  service_name: 'web',
  image: 'web:3',
  status: 'succeeded',
  started_at: '2026-09-24T10:00:00Z',
}

function renderHeader(isLive: boolean) {
  renderWithQuery(
    <DeployDetailI18n>
      <DeployHeader
        appName="web"
        attempt={attempt}
        outcome="live"
        isLive={isLive}
      />
    </DeployDetailI18n>,
  )
}

describe('DeployHeader instant undo chip', () => {
  it('shows the chip on the live deploy when a release is parked', async () => {
    undo.ready = true
    renderHeader(true)
    expect(await screen.findByText('instant undo ready')).toBeTruthy()
  })

  it.each([
    ['nothing is parked', true, false],
    ['the deploy is not live', false, true],
  ])('stays quiet when %s', async (_name, isLive, ready) => {
    undo.ready = ready
    renderHeader(isLive)
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(screen.queryByText('instant undo ready')).toBeNull()
  })
})
