import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type {
  AwsRdsCluster,
  AwsRdsClusterSnapshot,
  AwsRdsInstance,
} from '../../queries/cloudRds'
import { RdsCard } from './RdsCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))

const mutate = vi.fn()
const clusterMutate = vi.fn()
const snapDelete = vi.fn()
const connectMutate = vi.fn()
let connected: { name: string } | undefined
let snapError: Error | null = null
let snaps: AwsRdsClusterSnapshot[] = []
let instances: AwsRdsInstance[] = []
let clusters: AwsRdsCluster[] = []

vi.mock('../../queries/cloudRds', () => ({
  useAwsRds: () => ({ isPending: false, error: null, data: instances }),
  useAwsRdsAction: () => ({
    mutate,
    reset: vi.fn(),
    isError: false,
    error: null,
  }),
  useAwsRdsCreate: () => ({
    mutate: vi.fn(),
    isPending: false,
    isError: false,
    error: null,
  }),
  useAwsRdsEstimate: () => ({ data: undefined }),
  useAwsRdsConnect: () => ({
    mutate: connectMutate,
    isPending: false,
    isError: false,
    error: null,
    data: connected,
  }),
  useAwsRdsClusters: () => ({ data: { max_stop_days: 7, clusters } }),
  useAwsRdsClusterSnapshots: () => ({ data: snaps }),
  useAwsRdsClusterAction: () => ({
    mutate: clusterMutate,
    isError: false,
    error: null,
  }),
  useAwsRdsClusterSnapshotDelete: () => ({
    mutate: snapDelete,
    reset: vi.fn(),
    isPending: false,
    isError: snapError !== null,
    error: snapError,
  }),
}))

const base: AwsRdsInstance = {
  id: 'db1',
  engine: 'postgres',
  class: 'db.t4g.micro',
  status: 'available',
  host: 'h',
  port: 5432,
  allocated_gb: 20,
  multi_az: false,
  managed: true,
  est_monthly_usd: 12.5,
}

beforeEach(() => {
  mutate.mockReset()
  clusters = []
  snaps = []
  snapDelete.mockReset()
  snapError = null
  connectMutate.mockReset()
  connected = undefined
})

describe('RdsCard', () => {
  it('asks before deleting a cluster snapshot and shows the refusal', async () => {
    instances = []
    snaps = [
      { id: 'snap1', cluster_id: 'c1', status: 'available', managed: true },
    ] as AwsRdsClusterSnapshot[]
    snapError = new Error('AccessDenied: rds:DeleteDBClusterSnapshot')
    render(<RdsCard id="acct" canCreate={false} />)
    await userEvent.click(
      screen.getByRole('button', { name: 'services.rds.deleteSnapshot' }),
    )
    expect(snapDelete).not.toHaveBeenCalled()
    expect(screen.getByText(/AccessDenied/)).toBeInTheDocument()
    const confirm = screen
      .getAllByRole('button', { name: 'services.rds.deleteSnapshot' })
      .at(-1)
    await userEvent.click(confirm as HTMLElement)
    expect(snapDelete).toHaveBeenCalledWith('snap1', expect.anything())
  })

  it('offers snapshot and stop for a managed running instance, never adopt', () => {
    instances = [base]
    render(<RdsCard id="acct" canCreate={false} />)
    expect(
      screen.getByRole('button', { name: 'services.rds.snapshot' }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'services.rds.stop' }),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'services.rds.adopt' }),
    ).toBeNull()
    expect(
      screen.queryByRole('button', { name: 'services.rds.start' }),
    ).toBeNull()
  })

  it('stops an instance only after confirming', async () => {
    instances = [base]
    render(<RdsCard id="acct" canCreate={false} />)
    await userEvent.click(
      screen.getByRole('button', { name: 'services.rds.stop' }),
    )
    expect(mutate).not.toHaveBeenCalled()
    await userEvent.click(
      screen
        .getAllByRole('button', { name: 'services.rds.stop' })
        .at(-1) as HTMLElement,
    )
    expect(mutate).toHaveBeenCalledWith(
      { rid: 'db1', action: 'stop' },
      expect.anything(),
    )
  })

  it('offers only adopt for an unmanaged instance', async () => {
    instances = [{ ...base, managed: false }]
    render(<RdsCard id="acct" canCreate={false} />)
    expect(
      screen.queryByRole('button', { name: 'services.rds.stop' }),
    ).toBeNull()
    await userEvent.click(
      screen.getByRole('button', { name: 'services.rds.adopt' }),
    )
    expect(mutate).toHaveBeenCalledWith({ rid: 'db1', action: 'adopt' })
  })

  it('offers start for a stopped managed instance and hides create for non root', () => {
    instances = [{ ...base, status: 'stopped' }]
    render(<RdsCard id="acct" canCreate={false} />)
    expect(
      screen.getByRole('button', { name: 'services.rds.start' }),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'services.rds.create' }),
    ).toBeNull()
  })

  it('records an instance as a database and links to it', async () => {
    instances = [base]
    const { rerender } = render(<RdsCard id="acct" canCreate />)
    await userEvent.click(
      screen.getByRole('button', { name: 'services.rds.useInLevelrail' }),
    )
    expect(connectMutate).toHaveBeenCalledWith('db1')
    connected = { name: 'db1' }
    rerender(<RdsCard id="acct" canCreate />)
    expect(screen.getByRole('link')).toHaveTextContent('services.rds.connected')
    expect(screen.getByText(/services.rds.connectedNote/)).toBeInTheDocument()
  })

  it('shows create for root', () => {
    instances = []
    render(<RdsCard id="acct" canCreate />)
    expect(
      screen.getByRole('button', { name: 'services.rds.create' }),
    ).toBeInTheDocument()
  })

  it('starts a stopped cluster and shows the auto restart note', async () => {
    instances = []
    clusters = [
      {
        id: 'c1',
        engine: 'aurora-postgresql',
        status: 'stopped',
        members: [],
        managed: true,
      },
    ]
    render(<RdsCard id="acct" canCreate={false} />)
    expect(screen.getByText(/services.rds.autoRestart/)).toBeInTheDocument()
    await userEvent.click(
      screen.getByRole('button', { name: 'services.rds.start' }),
    )
    expect(clusterMutate).toHaveBeenCalledWith({ cid: 'c1', action: 'start' })
  })
})
