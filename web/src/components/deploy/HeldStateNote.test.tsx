import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { DeployApprovalResource } from '../../types/deployApproval'
import { HeldStateNote } from './HeldStateNote'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))

const hold: DeployApprovalResource = {
  id: 'dpa1',
  service_name: 'web',
  environment_id: 'env1',
  action: 'deploy',
  image: 'acme/web:2',
  status: 'pending',
  requested_by_type: 'token',
  requested_by: 't1',
  requested_by_name: 'bot',
  created_at: '2026-12-28T00:00:00Z',
  expires_at: '2026-12-29T00:00:00Z',
  held_agent_id: 'agent1',
  held_path: '/api/v1/apps/web/deploys',
}

describe('HeldStateNote', () => {
  it('warns when a hold has no state check', () => {
    render(<HeldStateNote approval={hold} />)
    expect(screen.getByText('stale.noState')).toBeInTheDocument()
  })

  it('stays quiet for a checked hold and a person request', () => {
    const { container, rerender } = render(
      <HeldStateNote approval={{ ...hold, state_digest: 'abc' }} />,
    )
    expect(container).toBeEmptyDOMElement()
    rerender(<HeldStateNote approval={{ ...hold, held_agent_id: undefined }} />)
    expect(container).toBeEmptyDOMElement()
  })
})
