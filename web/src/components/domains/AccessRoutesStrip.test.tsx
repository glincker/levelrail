import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import AccessRoutesStrip from './AccessRoutesStrip'
import type { AccessSetup } from '../../queries/accessSetup'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../BrandIcon', () => ({ BrandIcon: () => null }))

const setup: AccessSetup = {
  mode: 'ip',
  mode_source: 'detected',
  domain: '',
  options: [
    { mode: 'ip', state: 'ready', checks: [], dns_records: [] },
    { mode: 'domain', state: 'incomplete', checks: [], dns_records: [] },
    { mode: 'tunnel', state: 'not_set_up', checks: [], dns_records: [] },
  ],
  current: { dashboard_url: '', primary_domain: '', apps_base_domain: '' },
  suggestion: null,
}

describe('AccessRoutesStrip', () => {
  it('selects a route and offers the next step only when needed', () => {
    const onSelect = vi.fn()
    const onAdd = vi.fn()
    render(
      <AccessRoutesStrip
        setup={setup}
        values={{ ip: '203.0.113.7' }}
        viewing={null}
        addressProblem={false}
        isRoot
        onSelect={onSelect}
        onAdd={onAdd}
      />,
    )
    fireEvent.click(screen.getByRole('button', { name: /mode.ip.name/ }))
    expect(onSelect).toHaveBeenCalledWith('ip')
    fireEvent.click(screen.getByText('strip.addDomain'))
    expect(onAdd).toHaveBeenCalled()
    expect(screen.getAllByText('strip.connectTunnel')).toHaveLength(1)
  })
})
