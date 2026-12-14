import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { WebhookAttempts } from './WebhookAttempts'

vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => true }))

const rows = [
  {
    id: 'a1',
    kind: 'event',
    target_id: 'w1',
    delivery_id: 'd1',
    event: 'deploy.succeeded',
    attempt: 2,
    status_code: 500,
    duration_ms: 120,
    error: '',
    payload_sha256: 'x',
    payload_bytes: 10,
    created_at: '2026-12-13T10:00:00Z',
  },
]

describe('WebhookAttempts', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('lists attempts with a redeliver button', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify(rows), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          }),
        ),
      ),
    )
    renderWithQueryI18n(<WebhookAttempts kind="event" targetId="w1" />)
    expect(await screen.findByText('deploy.succeeded')).toBeTruthy()
    expect(screen.getByText('HTTP error')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Redeliver' })).toBeTruthy()
  })
})
