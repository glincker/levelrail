import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { PublishedPortsEditor } from './PublishedPortsEditor'
import type { AppDetail } from '../types/appDetail'
import { AllI18n } from '@/test/allI18n'

const update = vi.hoisted(() => ({
  mutate: vi.fn(),
  reset: vi.fn(),
  isPending: false,
  isError: true,
  error: new Error('host port 53/udp for service "web" is already published'),
}))

vi.mock('../queries/apps', () => ({ useUpdateApp: () => update }))
vi.mock('../hooks/useUnsavedGuard', () => ({ useUnsavedGuard: () => null }))

const app = {
  name: 'web',
  replicas: 1,
  bind_address: 'private',
  published_ports: [
    { host_port: 8080, container_port: 80, protocol: 'tcp' },
    { host_port: 53, container_port: 53, protocol: 'udp', bind: 'public' },
  ],
} as unknown as AppDetail

describe('PublishedPortsEditor', () => {
  it('shows a conflict on its row and keeps the per port bind', async () => {
    const user = userEvent.setup()
    render(<PublishedPortsEditor app={app} />, { wrapper: AllI18n })
    const rows = screen.getAllByRole('listitem')
    expect(within(rows[1]!).getByText(/already published/)).toBeInTheDocument()
    expect(within(rows[0]!).queryByText(/already published/)).toBeNull()

    await user.click(screen.getByRole('button', { name: 'Save ports' }))
    expect(update.mutate.mock.calls[0]?.[0]).toEqual({
      name: 'web',
      bind_address: 'private',
      published_ports: app.published_ports,
    })
  })
})
