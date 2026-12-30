import { useState } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import {
  deriveMonitorState,
  lastCheckAt,
  latestFailure,
  uptimePercent,
  suggestMonitorName,
} from '@/lib/monitors'
import { MonitorForm } from './MonitorForm'
import { MonitorsList } from './MonitorsSection'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Monitor, MonitorResults } from '../../types/monitor'

const results = (oks: boolean[]): MonitorResults => ({
  monitor_id: 'm1',
  raw: oks.map((ok, i) => ({ at: i + 1, ok, latency_ms: 10 })),
  rollup: [
    { bucket: 0, total: 4, failed: 1, avg_latency_ms: 5, max_latency_ms: 9 },
  ],
})

const mon: Monitor = {
  id: 'm1',
  name: 'Site',
  kind: 'http',
  interval_seconds: 60,
  timeout_ms: 5000,
  enabled: true,
  url: 'https://example.com',
  created_at: '2026-01-01T00:00:00Z',
}

describe('monitor helpers', () => {
  it('derives state from the newest result', () => {
    expect(deriveMonitorState(mon, results([true, false]))).toBe('down')
    expect(deriveMonitorState(mon, results([false, true]))).toBe('up')
    expect(deriveMonitorState(mon, undefined)).toBe('unknown')
    expect(deriveMonitorState({ enabled: false }, results([true]))).toBe(
      'paused',
    )
  })
  it('prefers the confirmed state and falls back when absent', () => {
    expect(
      deriveMonitorState({ enabled: true, state: 'suspect' }, results([true])),
    ).toBe('suspect')
    expect(
      deriveMonitorState({ enabled: true, state: 'recovering' }, undefined),
    ).toBe('recovering')
    expect(
      deriveMonitorState({ enabled: true, state: 'app_asleep' }, undefined),
    ).toBe('app_asleep')
    expect(deriveMonitorState({ enabled: true }, results([false]))).toBe('down')
  })
  it('gives the last check in milliseconds', () => {
    expect(lastCheckAt(results([true, false]))).toBe(2000)
  })
  it('computes uptime and name suggestion', () => {
    expect(uptimePercent(results([true]))).toBe(75)
    expect(suggestMonitorName('https://api.example.com/x')).toBe(
      'api.example.com',
    )
  })
})

describe('MonitorsList', () => {
  it('shows the empty hint', () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MonitorsList monitors={[]} onDelete={() => undefined} />
      </QueryClientProvider>,
    )
    expect(screen.getByText(/empty|No monitors/i)).toBeTruthy()
  })
})

describe('MonitorsList rotate control', () => {
  const hb: Monitor = { ...mon, id: 'h1', name: 'Nightly', kind: 'heartbeat' }
  it('offers rotate for heartbeat rows only and asks first', () => {
    const onRotate = vi.fn()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MonitorsList
          monitors={[mon, hb]}
          onDelete={() => undefined}
          onRotate={onRotate}
        />
      </QueryClientProvider>,
    )
    expect(screen.queryAllByLabelText(/rotate\.action/)).toHaveLength(1)
    fireEvent.click(screen.getByLabelText(/rotate\.action/))
    expect(onRotate).toHaveBeenCalledWith(hb)
  })
})

describe('MonitorsList pause toggle', () => {
  it('flips the label and fires the action once per click', () => {
    const onToggle = vi.fn()
    function Harness() {
      const [m, setM] = useState<Monitor>(mon)
      return (
        <QueryClientProvider client={new QueryClient()}>
          <MonitorsList
            monitors={[m]}
            onDelete={() => undefined}
            onToggle={(row) => {
              onToggle(row)
              setM({ ...row, enabled: !row.enabled })
            }}
          />
        </QueryClientProvider>
      )
    }
    render(<Harness />)
    expect(screen.queryByLabelText(/resume\.action/)).toBeNull()
    fireEvent.click(screen.getByLabelText(/pause\.action/))
    expect(onToggle).toHaveBeenCalledTimes(1)
    expect(onToggle).toHaveBeenCalledWith(mon)
    expect(screen.queryByLabelText(/pause\.action/)).toBeNull()
    fireEvent.click(screen.getByLabelText(/resume\.action/))
    expect(onToggle).toHaveBeenCalledTimes(2)
    expect(screen.getByLabelText(/pause\.action/)).toBeTruthy()
  })
})

describe('MonitorForm edit', () => {
  it('starts from the stored values and sends only what changed', async () => {
    const calls: { url: string; init?: RequestInit }[] = []
    vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
      calls.push({ url, init })
      return Promise.resolve(new Response(JSON.stringify(mon)))
    })
    const onDone = vi.fn()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MonitorForm monitor={mon} onDone={onDone} />
      </QueryClientProvider>,
    )
    const url = screen.getByLabelText<HTMLInputElement>(/form\.url|^URL$/)
    expect(url.value).toBe('https://example.com')
    fireEvent.change(url, { target: { value: 'https://example.com/b' } })
    fireEvent.click(screen.getByRole('button', { name: /edit\.save|^Save$/ }))
    await waitFor(() => {
      expect(onDone).toHaveBeenCalled()
    })
    const patch = calls.find((c) => c.init?.method === 'PATCH')
    expect(patch?.url).toBe('/api/v1/monitors/m1')
    expect(patch?.init?.body).toBe('{"url":"https://example.com/b"}')
    vi.unstubAllGlobals()
  })
})

describe('MonitorForm SDK check-ins', () => {
  it('turns the toggle on and sends only that field', async () => {
    const calls: { url: string; init?: RequestInit }[] = []
    vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
      calls.push({ url, init })
      return Promise.resolve(new Response(JSON.stringify(mon)))
    })
    const onDone = vi.fn()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MonitorForm
          monitor={{ ...mon, kind: 'heartbeat', url: undefined }}
          onDone={onDone}
        />
      </QueryClientProvider>,
    )
    fireEvent.click(
      screen.getByRole('checkbox', {
        name: /form\.sdkCheckIns|Sentry SDK check-ins/,
      }),
    )
    fireEvent.click(screen.getByRole('button', { name: /edit\.save|^Save$/ }))
    await waitFor(() => {
      expect(onDone).toHaveBeenCalled()
    })
    const patch = calls.find((c) => c.init?.method === 'PATCH')
    expect(patch?.init?.body).toBe('{"sdk_check_ins":true}')
    vi.unstubAllGlobals()
  })
})

describe('latestFailure', () => {
  it('returns the newest failed result only', () => {
    expect(latestFailure(results([false, false, true]))?.at).toBe(2)
    expect(latestFailure(results([true]))).toBeUndefined()
  })
})
