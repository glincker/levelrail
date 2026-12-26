import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { LightsailCreateDialog } from './LightsailCreateDialog'

const { mutate, list } = vi.hoisted(() => ({
  mutate: vi.fn(),
  list: (data: unknown[]) => () => ({ data, error: null }),
}))

vi.mock('../../queries/cloudLightsailCreate', () => ({
  useLightsailRegions: list([
    { name: 'r1', display_name: 'Region 1', zones: ['r1a'] },
  ]),
  useLightsailBundles: list([
    {
      id: 'nano',
      name: 'Nano',
      price_usd: 5,
      cpus: 1,
      ram_gb: 0.5,
      disk_gb: 20,
      allowed: true,
    },
  ]),
  useLightsailBlueprints: list([{ id: 'ub', name: 'Ubuntu', version: '24' }]),
  useCreateLightsailInstance: () => ({
    mutate,
    isPending: false,
    isSuccess: false,
    isError: true,
    error: new Error('lightsail: refused\nover the cap'),
  }),
}))

describe('LightsailCreateDialog', () => {
  it('shows the price and creates only after it is confirmed', async () => {
    render(
      <AllI18n>
        <LightsailCreateDialog id="a" />
      </AllI18n>,
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'New Lightsail server' }),
    )
    await userEvent.type(screen.getByLabelText('Server name'), 'web')
    for (const [label, value] of [
      ['Region', 'r1'],
      ['Availability zone', 'r1a'],
      ['Image', 'ub'],
      ['Size', 'nano'],
    ] as const) {
      await userEvent.selectOptions(screen.getByLabelText(label), value)
    }
    const create = screen.getByRole('button', { name: 'Create server' })
    expect(screen.getByText('$5.00 per month')).toBeInTheDocument()
    expect(create).toBeDisabled()
    await userEvent.click(screen.getByRole('checkbox'))
    await userEvent.click(create)
    expect(mutate).toHaveBeenCalledTimes(1)
    expect(create).toBeDisabled()
    expect(screen.getByRole('alert').textContent).toContain('over the cap')
  })
})
