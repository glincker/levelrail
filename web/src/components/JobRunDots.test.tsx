import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import jobsEn from '../locales/en/jobs.json'
import type { ScheduledTask } from '../types/scheduledTasks'
import { JobRunDots } from './JobRunDots'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['jobs'],
  defaultNS: 'jobs',
  resources: { en: { jobs: jobsEn } },
  interpolation: { escapeValue: false },
})

describe('JobRunDots', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows one dot per run, oldest first, and opens its log', async () => {
    const run = (id: string, status: string, day: number) => ({
      id,
      task_id: 'sct_1',
      status,
      started_at: `2026-12-0${day}T03:00:00Z`,
    })
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve({
          ok: true,
          json: () =>
            Promise.resolve(
              url.includes('/runs/')
                ? { ...run('b', 'failed', 2), output: 'boom' }
                : [run('b', 'failed', 2), run('a', 'success', 1)],
            ),
        }),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <JobRunDots
          appName="demo"
          task={{ id: 'sct_1', name: 'nightly' } as ScheduledTask}
        />
      </QueryClientProvider>,
    )
    const dots = await screen.findAllByRole('button')
    expect(dots).toHaveLength(2)
    expect(dots[0]).toHaveAccessibleName(/^Succeeded|success/i)
    await userEvent.click(dots[1] as HTMLElement)
    expect(await screen.findByText('boom')).toBeInTheDocument()
  })
})
