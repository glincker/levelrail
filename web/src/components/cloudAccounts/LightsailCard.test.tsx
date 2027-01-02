import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type {
  AwsLightsailInstance,
  AwsLightsailStaticIp,
} from '../../queries/cloudLightsail'
import { LightsailCard } from './LightsailCard'

const mutate = vi.fn()
let rows: AwsLightsailInstance[] = []
let ips: AwsLightsailStaticIp[] = []

vi.mock('../../queries/cloudLightsail', () => ({
  useAwsLightsailInstances: () => ({
    isPending: false,
    error: null,
    data: rows,
  }),
  useAwsLightsailStaticIps: () => ({
    isPending: false,
    error: null,
    data: ips,
  }),
  useAwsLightsailAction: () => ({
    mutate,
    reset: vi.fn(),
    isPending: false,
    isError: false,
    error: null,
  }),
}))

const base: AwsLightsailInstance = {
  name: 'web',
  state: 'running',
  bundle_id: 'nano_3_0',
  blueprint_id: 'ubuntu_22_04',
  zone: 'us-east-1a',
  managed: true,
}

beforeEach(() => {
  mutate.mockReset()
  ips = []
})

describe('LightsailCard', () => {
  it('stops a running managed server, and shows delete only for root', async () => {
    rows = [base]
    const { rerender } = render(<LightsailCard id="a" canDelete={false} />)
    await userEvent.click(
      screen.getByRole('button', { name: 'services.lightsail.stop' }),
    )
    expect(mutate).not.toHaveBeenCalled()
    await userEvent.click(
      screen
        .getAllByRole('button', { name: 'services.lightsail.stop' })
        .at(-1) as HTMLElement,
    )
    expect(mutate).toHaveBeenCalledWith(
      { kind: 'stop', name: 'web' },
      expect.anything(),
    )
    await userEvent.keyboard('{Escape}')
    expect(
      screen.queryByRole('button', { name: 'services.lightsail.delete' }),
    ).toBeNull()
    rerender(<LightsailCard id="a" canDelete />)
    expect(
      screen.getByRole('button', { name: 'services.lightsail.delete' }),
    ).toBeInTheDocument()
  })

  it('marks static IPs that no instance holds', () => {
    rows = []
    ips = [
      { name: 'a', ip: '1.2.3.4', attached: true, attached_to: 'web' },
      { name: 'b', ip: '5.6.7.8', attached: false },
    ]
    render(<LightsailCard id="a" canDelete={false} />)
    expect(screen.getByText('services.lightsail.heldBy')).toBeInTheDocument()
    expect(screen.getAllByText('services.lightsail.unattached')).toHaveLength(1)
    expect(
      screen.getAllByRole('button', { name: 'codeBlock.copy' }),
    ).toHaveLength(2)
  })

  it('offers no change on an unmanaged server', () => {
    rows = [{ ...base, managed: false }]
    render(<LightsailCard id="a" canDelete />)
    expect(
      screen.queryByRole('button', { name: 'services.lightsail.stop' }),
    ).toBeNull()
  })
})
