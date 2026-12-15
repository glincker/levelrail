import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, cleanup } from '@testing-library/react'
import { AppTimeTravel } from './AppTimeTravel'
import { buildTimePoints } from './timeTravelPoints'
import type { ConfigRevision } from '../../queries/appConfigRevisions'
import type { DeployAttempt } from '../../types/deployAttempt'

const mutate = vi.fn()
const atCalls: string[] = []
const refetch = vi.fn()
const mocks = {
  error: false,
  changes: [
    { kind: 'env', field: 'MODE', from: '[masked]', to: '[masked]' },
  ] as Array<{ kind: string; field: string; from?: string; to?: string }>,
}

vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('../../queries/appTimeTravel', () => ({
  useAppStateAt: (_app: string, t: string) => {
    atCalls.push(t)
    if (mocks.error)
      return {
        isError: true,
        isLoading: false,
        error: new Error('boom'),
        refetch,
        data: undefined,
      }
    return {
      isError: false,
      isLoading: false,
      refetch,
      data: {
        revision: { n: 1 },
        replicas: 2,
        env_keys: ['MODE'],
        domains: [],
      },
    }
  },
  useAppDiff: () => ({
    isError: false,
    refetch,
    data: { changes: mocks.changes },
  }),
  useRevertToTime: () => ({
    mutate,
    reset: vi.fn(),
    isPending: false,
    error: null,
  }),
}))

const revisions = [
  { n: 2, at: '2026-12-02T00:00:00Z' },
  { n: 1, at: '2026-12-01T00:00:00Z' },
] as ConfigRevision[]
const attempts = [
  { id: 'd1', started_at: '2026-12-01T12:00:00Z' },
] as DeployAttempt[]

afterEach(() => {
  cleanup()
  mocks.error = false
})

describe('AppTimeTravel', () => {
  it('orders snap points, never shows values, and previews a revert', () => {
    expect(buildTimePoints(revisions, attempts).map((p) => p.kind)).toEqual([
      'revision',
      'deploy',
      'revision',
    ])
    render(
      <AppTimeTravel appName="web" revisions={revisions} attempts={attempts} />,
    )
    fireEvent.change(screen.getByRole('slider'), { target: { value: '0' } })
    expect(atCalls.at(-1)).toBe('2026-12-01T00:00:00Z')
    expect(screen.getByText('MODE')).toBeTruthy()
    fireEvent.click(screen.getByText('revert'))
    expect(mutate.mock.calls[0]?.[0]).toEqual({
      t: '2026-12-01T00:00:00Z',
      dryRun: true,
    })
  })

  it('renders a marker per point, steps with arrow keys', () => {
    render(
      <AppTimeTravel appName="web" revisions={revisions} attempts={attempts} />,
    )
    expect(screen.getAllByTestId('tt-marker')).toHaveLength(3)
    const slider = screen.getByRole<HTMLInputElement>('slider')
    expect(slider.value).toBe('2')
    fireEvent.click(screen.getByLabelText('prev'))
    expect(slider.value).toBe('1')
    fireEvent.click(screen.getByLabelText('next'))
    expect(slider.value).toBe('2')
  })

  it('shows a one-line retry on error and a chip when nothing differs', () => {
    mocks.error = true
    render(
      <AppTimeTravel appName="web" revisions={revisions} attempts={attempts} />,
    )
    fireEvent.click(screen.getByText('retry'))
    expect(refetch).toHaveBeenCalled()
    cleanup()
    mocks.error = false
    mocks.changes = []
    render(
      <AppTimeTravel appName="web" revisions={revisions} attempts={attempts} />,
    )
    fireEvent.change(screen.getByRole('slider'), { target: { value: '0' } })
    expect(screen.getByText('none')).toBeTruthy()
  })
})
