import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import jobsEn from '../locales/en/jobs.json'
import { JobDialog } from './JobDialog'
import { createTestQueryClient } from '@/test/testQueryClient'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['jobs'],
  defaultNS: 'jobs',
  resources: { en: { jobs: jobsEn } },
  interpolation: { escapeValue: false },
})

describe('JobDialog presets', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('submits the cron of the clicked cadence card', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn(() =>
      Promise.resolve({
        ok: true,
        status: 201,
        json: () => Promise.resolve({ id: 'task_1' }),
      } as unknown as Response),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <JobDialog appName="demo-app" />
      </QueryClientProvider>,
    )

    await user.click(screen.getByRole('button', { name: /create job/i }))
    expect(screen.getByRole('radio', { name: /daily at night/i })).toBeChecked()
    await user.type(screen.getByLabelText('Command'), 'echo hi')
    await user.click(screen.getByRole('radio', { name: /every 15 minutes/i }))
    await user.click(screen.getByRole('button', { name: /^create job$/i }))

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    const init = (
      fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    )[1]
    const body = JSON.parse(init.body as string) as { schedule: string }
    expect(body.schedule).toBe('*/15 * * * *')
  })
})
