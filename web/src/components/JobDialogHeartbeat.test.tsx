import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import jobsEn from '../locales/en/jobs.json'
import { JobDialog } from './JobDialog'
import type { ScheduledTask } from '../types/scheduledTasks'
import { createTestQueryClient } from '@/test/testQueryClient'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['jobs'],
  defaultNS: 'jobs',
  resources: { en: { jobs: jobsEn } },
  interpolation: { escapeValue: false },
})

const task: ScheduledTask = {
  id: 'task_1',
  service_name: 'demo-app',
  name: 'nightly',
  mode: 'fresh',
  command: ['sh', '-c', 'echo hi'],
  schedule: '0 3 * * *',
  enabled: true,
  concurrency_policy: 'forbid',
  heartbeat_configured: true,
  heartbeat_host: 'ping.example.com',
  consecutive_failures: 0,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

async function saveWith(
  act: (user: ReturnType<typeof userEvent.setup>) => Promise<void>,
) {
  const user = userEvent.setup()
  const fetchMock = vi.fn<
    (url: string, init?: RequestInit) => Promise<Response>
  >(() => Promise.resolve(new Response(JSON.stringify(task), { status: 200 })))
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <JobDialog appName="demo-app" task={task} />
    </QueryClientProvider>,
  )
  await user.click(screen.getByRole('button', { name: /edit/i }))
  expect(screen.getByText(/ping\.example\.com/)).toBeInTheDocument()
  await act(user)
  await user.click(screen.getByRole('button', { name: 'Save changes' }))
  await waitFor(() => {
    expect(fetchMock.mock.calls.some(([, i]) => i?.method === 'PUT')).toBe(true)
  })
  const call = fetchMock.mock.calls.find(([, i]) => i?.method === 'PUT')
  return JSON.parse(call?.[1]?.body as string) as Record<string, unknown>
}

describe('JobDialog heartbeat', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('keeps the stored URL when other fields change', async () => {
    const body = await saveWith((user) =>
      user.type(screen.getByLabelText('Name'), '-2'),
    )
    expect(body).not.toHaveProperty('heartbeat_url')
    expect(body).not.toHaveProperty('heartbeat_clear')
  })

  it('sends heartbeat_clear', async () => {
    const body = await saveWith((user) =>
      user.click(
        screen.getByRole('switch', { name: 'Remove the stored ping URLs' }),
      ),
    )
    expect(body.heartbeat_clear).toBe(true)
  })
})
