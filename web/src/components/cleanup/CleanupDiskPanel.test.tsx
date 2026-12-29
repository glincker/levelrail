import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import type { CleanupTarget } from '../../types/cleanup'
import { CleanupDiskPanel } from './CleanupDiskPanel'

const GB = 1024 ** 3

function target(over: Partial<CleanupTarget>): CleanupTarget {
  return {
    id: 'janitor.images',
    category: 'docker',
    title: 'Unused images',
    description: '',
    policy_key: 'k',
    days: 7,
    mode: 'on',
    origin: 'existing',
    destructive: true,
    floor: 0,
    usage: { rows: 4, bytes: 2 * GB },
    last_run: null,
    next_run: null,
    reclaimable_bytes: GB,
    ...over,
  }
}

let puts: { url: string; body: string }[] = []
let bounds: {
  days_until_full_min?: number
  days_until_full_max?: number | null
} = {}

beforeEach(() => {
  puts = []
  bounds = {}
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      let body: unknown = {}
      if (init?.method === 'PUT')
        puts.push({ url, body: typeof init.body === 'string' ? init.body : '' })
      else if (url.includes('disk/history'))
        body = {
          samples: [],
          retention_days: 90,
          forecast: { days_until_full: 12, basis_days: 30, ...bounds },
        }
      else if (url.includes('docker') || url.includes('system'))
        body = { data_dir_total_bytes: 100 * GB, data_dir_free_bytes: 4 * GB }
      else if (url.includes('settings/runtime'))
        body = { settings: [], restart: { supported: false } }
      else if (url.includes('/cleanup/runs'))
        body = { runs: [], next_cursor: '' }
      return Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve(body),
      })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('CleanupDiskPanel', () => {
  it('shows the category row with its mode badge and reclaimable bytes', async () => {
    await renderInRouter(<CleanupDiskPanel targets={[target({})]} canEdit />)
    expect(await screen.findByText(/GiB reclaimable/)).toBeInTheDocument()
    expect(screen.getByText('Auto')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Clean now' })).toBeEnabled()
  })

  it('says how long until the disk is full', async () => {
    await renderInRouter(<CleanupDiskPanel targets={[target({})]} canEdit />)
    expect(await screen.findByText(/full in about 12 days/)).toBeInTheDocument()
  })

  it('shows the range between the soonest and latest date', async () => {
    bounds = { days_until_full_min: 9, days_until_full_max: 21 }
    await renderInRouter(<CleanupDiskPanel targets={[target({})]} canEdit />)
    expect(await screen.findByText(/full in 9 to 21 days/i)).toBeInTheDocument()
  })

  it('saves the thresholds through runtime settings', async () => {
    await renderInRouter(<CleanupDiskPanel targets={[target({})]} canEdit />)
    const low = await screen.findByLabelText('Start under (% free)')
    await userEvent.clear(low)
    await userEvent.type(low, '12')
    await userEvent.click(screen.getByRole('button', { name: 'Save limits' }))
    await vi.waitFor(() => {
      expect(puts.some((p) => p.url.includes('cleanup.low_disk_percent'))).toBe(
        true,
      )
    })
  })

  it('disables edits for non-root users', async () => {
    await renderInRouter(
      <CleanupDiskPanel targets={[target({})]} canEdit={false} />,
    )
    expect(
      await screen.findByRole('button', { name: 'Clean now' }),
    ).toBeDisabled()
  })
})
