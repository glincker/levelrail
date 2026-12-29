import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { DeployNextAction } from './DeployNextAction'

const apply = vi.fn()
vi.mock('../../queries/fixit', () => ({
  useApplyFix: () => ({ mutate: apply, isPending: false }),
  fixesQueryOptions: () => ({ queryKey: ['fixes'] }),
}))
vi.mock('../../queries/systemPrune', () => ({
  useTriggerSystemPrune: () => ({
    mutate: vi.fn(),
    reset: vi.fn(),
    isPending: false,
    isError: false,
  }),
}))
vi.mock('@tanstack/react-query', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-query')>()),
  useQuery: () => ({ data: {}, isPending: false }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a>{children}</a>,
}))
vi.mock('../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))

const base = {
  pending: false,
  onLogs: vi.fn(),
  onRollback: vi.fn(),
  retryControl: null,
}

describe('DeployNextAction one-step fixes', () => {
  it('shows free disk and retry', () => {
    render(
      <DeployNextAction
        {...base}
        kind="disk"
        disk={{ appName: 'web', buildFailed: true, onRetry: vi.fn() }}
      />,
    )
    expect(
      screen.getByRole('button', { name: /deployNext.disk.action/ }),
    ).toBeTruthy()
  })

  it('applies the swap fix', async () => {
    render(
      <DeployNextAction {...base} kind="swap" swap={{ onRetry: vi.fn() }} />,
    )
    await userEvent.click(
      screen.getByRole('button', { name: /deployNext.swap.action/ }),
    )
    expect(apply).toHaveBeenCalledWith(
      { id: 'host.swap.create' },
      expect.anything(),
    )
  })

  it('offers the registry link on a rate limit', () => {
    render(<DeployNextAction {...base} kind="ratelimit" />)
    expect(screen.getByText('deployNext.ratelimit.action')).toBeTruthy()
  })
})
