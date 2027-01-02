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

  function renderWith(targetId: string, destinations: unknown[]) {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify(destinations), { status: 200 }),
        ),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ControlPlaneDrSettings status={{ ...status, target_id: targetId }} />
        </QueryClientProvider>
      </AllI18n>,
    )
  }
  const dest = (id: string) => ({ id, name: `name-${id}`, bucket: 'b' })

  it('preselects the only destination', async () => {
    renderWith('', [dest('one')])
    await waitFor(() => {
      expect(
        screen.getByRole('combobox', { name: 'Backup destination' }),
      ).toHaveTextContent(/name-one/)
    })
  })

  it('preselects nothing among two destinations', async () => {
    renderWith('', [dest('one'), dest('two')])
    const box = await screen.findByRole('combobox', {
      name: 'Backup destination',
    })
    expect(box).not.toHaveTextContent(/name-(one|two)/)
  })

  it('offers adding storage in place when there is none', async () => {
    renderWith('', [])
    expect(
      await screen.findByRole('button', { name: 'Add storage' }),
    ).toBeInTheDocument()
  })

  it('shows a load error instead of offering to add storage', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new Error('down'))),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ControlPlaneDrSettings status={status} />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Add storage' })).toBeNull()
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
