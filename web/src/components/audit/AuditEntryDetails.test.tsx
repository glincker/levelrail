import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { AuditEntryDetails } from './AuditEntryDetails'

vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))

const entry = {
  id: 'aud_1',
  actor_type: 'user',
  actor_id: 'u1',
  actor_name: 'Sam',
  ability: 'deploy',
  method: 'POST',
  path: '/api/v1/apps/shop/deploy',
  status_code: 200,
  remote_addr: '',
  created_at: '2026-12-18T00:00:00Z',
  client_kind: 'dashboard',
}

describe('AuditEntryDetails', () => {
  it('links the row to the app it touched', async () => {
    renderWithQueryI18n(<AuditEntryDetails entry={entry} onClose={() => {}} />)
    expect(
      await screen.findByRole('link', { name: 'Open app shop' }),
    ).toBeInTheDocument()
  })
})
