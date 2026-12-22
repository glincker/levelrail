import { describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { CostExploration, CostServer } from '../../types/costExplorer'
import { CostServers } from './CostServers'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))
vi.mock('../../queries/nodes', () => ({
  useNodeListOptional: () => ({ data: [] }),
}))

const server = (
  node_id: string,
  monthly_price: number | null,
  extra: Partial<CostServer> = {},
): CostServer => ({
  node_id,
  monthly_price,
  idle_share: null,
  apps: [],
  ...extra,
})

const amounts = (root: HTMLElement, id: string) =>
  within(root)
    .getAllByTestId(id)
    .map((el) => Number(el.textContent?.replace(/[^0-9.]/g, '')))
const sum = (values: number[]) => values.reduce((a, b) => a + b, 0)

describe('CostServers', () => {
  it('groups by cloud and region, adds up, and lists unpriced apart', () => {
    const data = {
      currency: 'USD',
      servers: [
        server('a', 12, { provider: 'digitalocean', region: 'nyc3' }),
        server('b', 24, { provider: 'digitalocean', region: 'fra1' }),
        server('c', 6, { provider: 'digitalocean', region: 'nyc3' }),
        server('d', 4.5, { provider: 'hetzner', region: 'fsn1' }),
        server('e', 10),
        server('f', null, {
          provider: 'hetzner',
          list_price: 5,
          list_currency: 'EUR',
        }),
      ],
    } as CostExploration
    renderWithQueryI18n(<CostServers data={data} />)

    const total = screen.getByTestId('servers-total')
    expect(total).toHaveTextContent('56.50')
    const clouds = amounts(document.body, 'cloud-total')
    expect(clouds).toEqual([42, 4.5, 10])
    expect(sum(clouds)).toBe(56.5)

    const ocean = screen.getByRole('region', { name: 'DigitalOcean' })
    expect(amounts(ocean, 'region-total')).toEqual([24, 18])
    expect(
      within(ocean).getByRole('img', { name: 'DigitalOcean' }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('region', { name: 'No cloud recorded' }),
    ).toBeInTheDocument()

    const unknown = screen.getByRole('region', { name: 'Price unknown' })
    expect(within(unknown).getByText('f')).toBeInTheDocument()
    expect(within(unknown).queryByTestId('cloud-total')).not.toBeInTheDocument()
  })
})
