import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { InvitesTable } from './InvitesTable'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

const invite = (id: string) => ({
  id,
  email: `${id}@example.com`,
  role: 'viewer',
  abilities: ['read' as const],
  created_at: '2026-09-01T10:00:00Z',
  expires_at: '2026-09-08T10:00:00Z',
  expired: false,
})

describe('InvitesTable filter', () => {
  it('narrows by email and says when nothing matches', async () => {
    const user = userEvent.setup()
    renderWithQueryI18n(
      <InvitesTable
        invites={[invite('sam'), invite('kim')]}
        links={{}}
        isRoot
      />,
    )
    const box = await screen.findByRole('searchbox')
    await user.type(box, 'kim')
    expect(screen.queryByText('sam@example.com')).toBeNull()
    expect(screen.getByText('kim@example.com')).toBeInTheDocument()

    await user.type(box, 'zzz')
    expect(screen.getByRole('status')).toHaveTextContent(
      'Nothing matches this filter.',
    )
  })
})
