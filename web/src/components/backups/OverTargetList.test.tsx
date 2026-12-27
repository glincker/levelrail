import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import '../../i18n'
import { OverTargetList } from './OverTargetList'

describe('OverTargetList', () => {
  it('lists the over-target resources with age, target and a button', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <OverTargetList
          count={1}
          resources={[
            {
              kind: 'database',
              name: 'orders',
              state: 'ok',
              rpo_seconds: 259200,
              target_rpo_seconds: 86400,
              rpo_over_target: true,
            },
          ]}
          rows={[
            {
              kind: 'database',
              name: 'orders',
              state: 'unverified',
              primary_action: 'restore',
              total_bytes: 1,
              backup_count: 1,
              encrypted: false,
              target_id: 't1',
            },
          ]}
        />
      </QueryClientProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: /over its/ }),
    )
    expect(screen.getByText('orders')).toBeTruthy()
    expect(screen.getByText(/3d/)).toBeTruthy()
    expect(screen.getByRole('button', { name: /back up now/i })).toBeTruthy()
  })
})
