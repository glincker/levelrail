import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import jobsEn from '../locales/en/jobs.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { DEFAULT_JOB_VALUES } from '../lib/jobForm'
import type { ScheduledTask } from '../types/scheduledTasks'
import {
  JobCreatedNotice,
  JobOutcomeLine,
  SavedCommandChips,
} from './JobDialogExtras'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['jobs'],
  defaultNS: 'jobs',
  resources: { en: { jobs: jobsEn } },
  interpolation: { escapeValue: false },
})

describe('saved command chips', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('does not offer a command whose text is hidden', async () => {
    vi.stubGlobal('fetch', () =>
      Promise.resolve(
        new Response(
          JSON.stringify([
            { name: 'migrate', command: 'make migrate' },
            { name: 'secret' },
          ]),
          { status: 200 },
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <SavedCommandChips app="web" onPick={vi.fn()} />
      </QueryClientProvider>,
    )
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /migrate/ })).toBeTruthy()
    })
    expect(screen.queryByRole('button', { name: /secret/ })).toBeNull()
  })
})

describe('job outcome line', () => {
  const values = { ...DEFAULT_JOB_VALUES, command: 'make backup' }

  it('says when it runs and what overlap and missed runs do', () => {
    render(
      <JobOutcomeLine
        app="web"
        values={values}
        cron="0 3 * * *"
        now={Date.UTC(2026, 0, 1)}
      />,
    )
    expect(
      screen.getByText(/web runs "make backup".*skipped.*missed runs/i),
    ).toBeTruthy()
  })

  it('is hidden while the form is invalid', () => {
    const { container } = render(
      <JobOutcomeLine
        app="web"
        values={{ ...values, command: '' }}
        cron="0 3 * * *"
      />,
    )
    expect(container.firstChild).toBeNull()
  })
})

describe('job created notice', () => {
  it('offers to run the new job and see its runs', async () => {
    const onSeeRuns = vi.fn()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <JobCreatedNotice
          app="web"
          task={{ id: 't1', name: 'nightly' } as ScheduledTask}
          onSeeRuns={onSeeRuns}
          onDismiss={vi.fn()}
        />
      </QueryClientProvider>,
    )
    expect(screen.getByRole('button', { name: /run now/i })).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: /see runs/i }))
    expect(onSeeRuns).toHaveBeenCalled()
  })
})
