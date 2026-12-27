import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { ControlPlaneDr } from '../queries/controlPlaneDr'
import { AllI18n } from '../test/allI18n'
import { ControlPlaneDrSettings } from './ControlPlaneDrSettings'

const status = {
  enabled: true,
  target_id: 'bkt_1',
  recipients: [],
  schedule: '',
  drill_schedule: '',
  retain_daily: 1,
  retain_weekly: 1,
  retain_monthly: 1,
  escrow_target_id: '',
  include_certs: true,
} as unknown as ControlPlaneDr

describe('ControlPlaneDrSettings', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('saves the certificate choice', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(JSON.stringify(init?.method === 'PUT' ? status : []), {
          status: 200,
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ControlPlaneDrSettings status={status} />
        </QueryClientProvider>
      </AllI18n>,
    )
    await userEvent.click(
      screen.getByRole('switch', { name: 'Include certificates' }),
    )
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      const put = fetchMock.mock.calls.find((c) => c[1]?.method === 'PUT')
      expect(JSON.parse(put?.[1]?.body as string)).toMatchObject({
        include_certs: false,
        copy_target_id: '',
      })
    })
  })
})
