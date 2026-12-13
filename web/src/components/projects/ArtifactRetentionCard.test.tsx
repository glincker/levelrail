import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ArtifactRetentionCard } from './ArtifactRetentionCard'
import retentionEn from '../../locales/en/projectArtifactRetention.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['projectArtifactRetention'],
  defaultNS: 'projectArtifactRetention',
  resources: { en: { projectArtifactRetention: retentionEn } },
  interpolation: { escapeValue: false },
})

function jsonRes(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: new Headers(),
    json: () => Promise.resolve(body),
  } as unknown as Response
}

function renderCard() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <ArtifactRetentionCard projectId="p1" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('ArtifactRetentionCard', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows the inherited defaults and saves the project own limits', async () => {
    const calls: { method: string; body?: string }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        const method = init?.method ?? 'GET'
        calls.push({ method, body: init?.body as string | undefined })
        if (method === 'PUT') return Promise.resolve(jsonRes({}))
        return Promise.resolve(
          jsonRes({
            project_id: 'p1',
            keep_runs: 20,
            keep_days: 0,
            own: false,
          }),
        )
      }),
    )
    renderCard()
    expect(
      await screen.findByText(/Using the global defaults: 20 runs/),
    ).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Use defaults' })).toBeNull()

    const user = userEvent.setup()
    const runs = screen.getByLabelText('Newest runs to keep')
    await user.clear(runs)
    await user.type(runs, '5')
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(calls.some((c) => c.method === 'PUT')).toBe(true),
    )
    const put = calls.find((c) => c.method === 'PUT')
    expect(JSON.parse(put?.body ?? '{}')).toEqual({
      keep_runs: 5,
      keep_days: 0,
    })
  })

  it('offers to clear own limits and rejects a negative value', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        const method = init?.method ?? 'GET'
        calls.push(method)
        if (method === 'DELETE') return Promise.resolve(jsonRes({}, 204))
        return Promise.resolve(
          jsonRes({
            project_id: 'p1',
            keep_runs: 10,
            keep_days: 30,
            own: true,
          }),
        )
      }),
    )
    renderCard()
    expect(
      await screen.findByText('This project uses its own limits.'),
    ).toBeTruthy()

    const user = userEvent.setup()
    const days = screen.getByLabelText('Days to keep')
    await user.clear(days)
    await user.type(days, '-1')
    expect(screen.getByRole('button', { name: 'Save' })).toHaveProperty(
      'disabled',
      true,
    )

    await user.click(screen.getByRole('button', { name: 'Use defaults' }))
    await waitFor(() => expect(calls).toContain('DELETE'))
  })
})
