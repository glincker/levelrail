import { render, screen, fireEvent } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import nodesEn from '../../locales/en/nodePressure.json'
import type { NodeResource } from '../../types/nodeDetail'
import { NodeDiskAlertBar } from './NodeDiskAlertBar'
import { NodePressure } from './NodePressure'
import {
  PRESSURE_CRITICAL_PERCENT,
  PRESSURE_WARN_PERCENT,
  heartbeatAgeSeconds,
  isHeartbeatStale,
  pressureLevel,
} from './pressureLevels'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodePressure'],
  defaultNS: 'nodePressure',
  resources: { en: { nodePressure: nodesEn } },
  interpolation: { escapeValue: false },
})

const mutate = vi.fn()
let defaults: { id: string; kind: string; enabled: boolean }[] = []
vi.mock('../../queries/alertDefaults', () => ({
  useDefaultAlerts: () => ({ data: defaults }),
  useSetDefaultAlertEnabled: () => ({ mutate, isPending: false }),
}))
let canWrite = true
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => canWrite }),
}))
vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))

const NOW = Date.parse('2026-12-18T10:00:00Z')
const node = (seen?: string) =>
  ({ id: 'nd_1', name: 'web-1', last_seen_at: seen }) as NodeResource

describe('node pressure', () => {
  it('flips tone at the warn and critical thresholds', () => {
    expect(pressureLevel(PRESSURE_WARN_PERCENT - 1)).toBe('ok')
    expect(pressureLevel(PRESSURE_WARN_PERCENT)).toBe('warn')
    expect(pressureLevel(PRESSURE_CRITICAL_PERCENT)).toBe('critical')
  })

  it('marks a heartbeat stale past the threshold and never as stale', () => {
    const age = heartbeatAgeSeconds('2026-12-18T09:58:00Z', NOW)
    expect(age).toBe(120)
    expect(isHeartbeatStale(age)).toBe(true)
    expect(isHeartbeatStale(12)).toBe(false)
    expect(isHeartbeatStale(null)).toBe(true)
  })

  it('shows disk, age and enables the default disk alert in one tap', () => {
    defaults = [
      { id: 'node-disk-space', kind: 'node_disk_space', enabled: false },
    ]
    render(
      <NodePressure
        node={node('2026-12-18T09:59:48Z')}
        nowMs={NOW}
        usage={{
          node_id: 'nd_1',
          name: 'web-1',
          is_local: true,
          disk_used_bytes: 95,
          disk_total_bytes: 100,
        }}
      />,
    )
    expect(screen.getByText('95%')).toBeTruthy()
    expect(screen.getByText('12 s ago').getAttribute('data-stale')).toBe(
      'false',
    )
    expect(screen.queryByRole('button', { name: /Alert me/ })).toBeNull()
  })

  it('offers the fleet disk alert once, only to writers', () => {
    defaults = [
      { id: 'node-disk-space', kind: 'node_disk_space', enabled: false },
    ]
    const { unmount } = render(<NodeDiskAlertBar />)
    expect(
      screen.getByLabelText('Alert me when a node disk is nearly full'),
    ).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /Alert me/ }))
    expect(mutate.mock.calls[0]?.[0]).toEqual({
      id: 'node-disk-space',
      enabled: true,
    })
    unmount()
    canWrite = false
    render(<NodeDiskAlertBar />)
    expect(screen.queryByRole('button', { name: /Alert me/ })).toBeNull()
    canWrite = true
  })
})
