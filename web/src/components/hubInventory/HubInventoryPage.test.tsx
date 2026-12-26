import { fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { HubInventoryPage } from './HubInventoryPage'

const row = (name: string, extra: Record<string, unknown>) => ({
  hub: 'hetzner',
  kind: 'server',
  id: name,
  name,
  region: 'fsn1',
  state: 'running',
  labels: null,
  url: '',
  ...extra,
})

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a>{children}</a>,
}))
vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({ children }: { children: ReactNode }) => <>{children}</>,
}))
vi.mock('@/components/AddNodeWizard', () => ({
  AddNodeWizard: (p: { sshHost?: string; sshName?: string }) => (
    <p>
      wizard {p.sshHost} {p.sshName}
    </p>
  ),
}))
vi.mock('./hubInventoryFormat', () => ({
  COST_CURRENCY: 'USD',
  useHubInventoryT: () => (key: string) => key,
}))
vi.mock('@/queries/hubInventory', () => ({
  HUB_INVENTORY_KINDS: ['server', 'volume'],
  HUB_INVENTORY_PAGE_SIZE: 50,
  useHubInventory: () => ({
    isPending: false,
    isError: false,
    data: {
      items: [
        row('Web 01', { public_ip: '203.0.113.7' }),
        row('no-address', {}),
        row('disk', { kind: 'volume', public_ip: '203.0.113.8' }),
      ],
      total: 3,
      summary: { by_hub: {}, by_kind: {} },
      errors: [],
    },
  }),
}))

describe('HubInventoryPage', () => {
  it('opens the wizard filled in, only for unlinked servers with an address', () => {
    render(<HubInventoryPage />)
    const buttons = screen.getAllByRole('button', { name: 'linked.add' })
    expect(buttons).toHaveLength(1)
    fireEvent.click(buttons[0] as HTMLElement)
    expect(screen.getByText('wizard 203.0.113.7 web-01')).toBeTruthy()
  })
})
