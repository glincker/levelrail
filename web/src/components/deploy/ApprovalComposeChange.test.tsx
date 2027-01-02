import { describe, expect, it } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { DeployApprovalResource } from '../../types/deployApproval'
import { ApprovalComposeChange } from './ApprovalComposeChange'

const approval: DeployApprovalResource = {
  id: 'a1',
  service_name: 'stack',
  environment_id: 'production',
  action: 'deploy',
  image: 'stack:abc',
  status: 'pending',
  requested_by_type: 'system',
  requested_by: 'system',
  requested_by_name: 'system',
  created_at: '2026-12-18T00:00:00Z',
  expires_at: '2026-12-19T00:00:00Z',
}

describe('ApprovalComposeChange', () => {
  it('shows the file and both profile lists when they differ', async () => {
    renderWithQueryI18n(
      <ApprovalComposeChange
        approval={{
          ...approval,
          compose_path: 'docker/compose.yml',
          profiles: [],
          deployed_profiles: ['jobs'],
        }}
      />,
    )
    expect(
      await screen.findByText('Profiles change from jobs to none'),
    ).toBeInTheDocument()
    expect(
      screen.getByText('Compose file: docker/compose.yml'),
    ).toBeInTheDocument()
  })

  it('claims no change when the running profiles are unknown', async () => {
    renderWithQueryI18n(
      <ApprovalComposeChange approval={{ ...approval, profiles: ['jobs'] }} />,
    )
    expect(await screen.findByText('Profiles: jobs')).toBeInTheDocument()
    expect(screen.queryByText(/change from/)).not.toBeInTheDocument()
  })

  it('shows the port choices even without compose profiles', async () => {
    renderWithQueryI18n(
      <ApprovalComposeChange
        approval={{ ...approval, port_choices: ['db 5432/tcp keep public'] }}
      />,
    )
    expect(
      await screen.findByText('db 5432/tcp keep public'),
    ).toBeInTheDocument()
    expect(screen.getByText('Port choices to apply:')).toBeInTheDocument()
    expect(screen.queryByText(/Profiles/)).not.toBeInTheDocument()
  })
})
