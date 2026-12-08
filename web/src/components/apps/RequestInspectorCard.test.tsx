import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { RequestCapture } from '../../types/requestCapture'
import { RequestInspectorCard } from './RequestInspectorCard'

const abilities = vi.hoisted(() => ({ allow: true }))
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => abilities.allow }),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => abilities.allow }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
  abilities.allow = true
})

const summary = {
  id: '12',
  at: '2026-12-01T10:00:00Z',
  method: 'POST',
  host: 'web.example.test',
  path: '/hook',
  status: 500,
  duration_ms: 12.4,
  body_bytes: 9,
  body_truncated: false,
  replayable: true,
}

function capture(active: boolean, requests = [summary]): RequestCapture {
  return {
    app: 'web',
    capture: {
      active,
      expires_at: new Date(
        Date.now() + (active ? 600_000 : -1000),
      ).toISOString(),
      requests: requests.length,
      bytes: 1,
      dropped: 0,
    },
    requests,
  }
}

function stubApi(list: unknown, status = 200) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    let body = list
    if (url.endsWith('/replay')) {
      body = { status: 201, duration_ms: 3, headers: {}, body_truncated: false }
    } else if (url.endsWith('/requests/12')) {
      body = {
        ...summary,
        headers: { Authorization: ['[redacted]'] },
        body: '<img src=x onerror=alert(1)>',
      }
    }
    return Promise.resolve(
      new Response(JSON.stringify(body), {
        status: init?.method ? 200 : status,
      }),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderCard() {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AllI18n>
        <RequestInspectorCard name="web" />
      </AllI18n>
    </QueryClientProvider>,
  )
}

describe('RequestInspectorCard', () => {
  it('shows off and starts a capture with the server default', async () => {
    const fetchMock = stubApi({
      app: 'web',
      capture: { active: false, requests: 0, bytes: 0, dropped: 0 },
      requests: [],
    })
    renderCard()
    expect(await screen.findByText(/Capture is off/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Start capture' }))
    await vi.waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/web/request-capture',
        expect.objectContaining({ method: 'POST', body: '{}' }),
      )
    })
  })

  it('shows waiting and time left while active', async () => {
    stubApi(capture(true, []))
    renderCard()
    expect(await screen.findByText('Waiting for traffic.')).toBeInTheDocument()
    expect(screen.getByRole('timer')).toHaveTextContent(/left/)
    expect(screen.getByRole('button', { name: 'Stop' })).toBeInTheDocument()
  })

  it('renders the body as text and replays only after confirming', async () => {
    const fetchMock = stubApi(capture(false))
    renderCard()
    expect(await screen.findByText(/Capture ended/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '/hook' }))
    expect(
      await screen.findByText('<img src=x onerror=alert(1)>'),
    ).toBeInTheDocument()
    expect(document.querySelector('img[src="x"]')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Replay' }))
    expect(
      await screen.findByText(/re-runs a real request/),
    ).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalledWith(
      expect.stringContaining('/replay'),
      expect.anything(),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Replay request' }))
    expect(await screen.findByText('201')).toBeInTheDocument()
  })

  it('says when the caller may not read captures', async () => {
    stubApi({ error: 'forbidden' }, 403)
    renderCard()
    expect(await screen.findByText(/read:sensitive/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Start capture' })).toBeNull()
  })
})
