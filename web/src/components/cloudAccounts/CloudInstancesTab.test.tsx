import { cleanup, fireEvent, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/lib/apiError'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { CloudInstancesTab } from './CloudInstancesTab'

const state = vi.hoisted(() => ({ probeError: null as Error | null }))
const mutate = vi.hoisted(() => vi.fn())
const idle = vi.hoisted(() => () => ({
  isPending: false,
  isError: false,
  error: null,
  mutate: vi.fn(),
  reset: vi.fn(),
}))

vi.mock('../../hooks/useCloudAccountActions', () => ({
  useCloudAccountActions: () => ({ view: true, operate: true }),
}))
vi.mock('../../queries/cloudAccounts', () => ({
  useCloudInstances: () => ({
    isPending: false,
    isError: false,
    isFetching: false,
    dataUpdatedAt: 0,
    refetch: vi.fn(),
    data: [
      {
        id: 'i-1',
        name: 'web-1',
        state: 'running',
        shape: 's',
        region: 'r',
        managed: true,
        read_only: false,
        tags: {},
      },
    ],
  }),
  useCloudInstance: () => ({
    isError: state.probeError !== null,
    error: state.probeError,
    data: state.probeError ? undefined : { verbs: ['reboot'] },
  }),
  useCloudInstanceAction: () => ({ ...idle(), mutate }),
  useResizeInstance: idle,
  useTerminateInstance: idle,
}))
vi.mock('./CloudInstanceDrawer', () => ({ CloudInstanceDrawer: () => null }))
vi.mock('./ResizeInstanceDialog', () => ({ ResizeInstanceDialog: () => null }))

afterEach(() => {
  cleanup()
  mutate.mockReset()
  state.probeError = null
})

describe('cloud instances', () => {
  it('asks for the node name when the machine backs a node', () => {
    mutate.mockImplementationOnce(
      (_vars, opts: { onError: (e: Error) => void }) => {
        opts.onError(
          new ApiError(
            400,
            'this machine backs the node edge-1, send confirm set to that node name',
          ),
        )
      },
    )
    renderWithQueryI18n(<CloudInstancesTab accountId="a1" provider="hetzner" />)
    fireEvent.click(screen.getByRole('button', { name: 'Reboot' }))
    expect(screen.getByText('web-1 runs the node edge-1')).toBeTruthy()
    expect(mutate).toHaveBeenCalledTimes(1)
  })

  it('says why actions are missing when the capability check fails', () => {
    state.probeError = new Error('token expired')
    renderWithQueryI18n(<CloudInstancesTab accountId="a1" provider="hetzner" />)
    expect(screen.getByText(/token expired/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeTruthy()
  })
})
