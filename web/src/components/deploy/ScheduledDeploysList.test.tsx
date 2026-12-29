import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { createInstance } from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import smartDeployEn from '@/locales/en/smartDeploy.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { ScheduledDeploysList } from './ScheduledDeploysList'

const i18n = createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { smartDeploy: smartDeployEn } },
  defaultNS: 'smartDeploy',
  interpolation: { escapeValue: false },
})

describe('ScheduledDeploysList', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('warns about a freeze and confirms before canceling', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve(
            url.endsWith('/deploy-freeze')
              ? {
                  windows: [],
                  status: { frozen: true, until: '2099-01-02T00:00:00Z' },
                }
              : init?.method === 'DELETE'
                ? {}
                : [
                    {
                      id: 's2',
                      service_name: 'shop',
                      kind: 'image',
                      image: 'nginx:2',
                      run_at: '2099-01-01T00:00:00Z',
                      status: 'pending',
                      created_at: '2026-01-01T00:00:00Z',
                    },
                  ],
          ),
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <ScheduledDeploysList appName="shop" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    const deleted = () =>
      fetchMock.mock.calls.some(([, init]) => init?.method === 'DELETE')
    expect(await screen.findByText(/will be skipped/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(deleted()).toBe(false)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Cancel deploy' }),
    )
    await waitFor(() => {
      expect(deleted()).toBe(true)
    })
  })

  it('schedules a missed image deploy again', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve(
            url.endsWith('/deploy-freeze')
              ? { windows: [], status: { frozen: false } }
              : init?.method === 'POST'
                ? {}
                : [
                    {
                      id: 's1',
                      service_name: 'shop',
                      kind: 'image',
                      image: 'nginx:1',
                      run_at: '2026-01-01T00:00:00Z',
                      status: 'missed',
                      created_at: '2026-01-01T00:00:00Z',
                    },
                  ],
          ),
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <ScheduledDeploysList appName="shop" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Run again' }),
    )
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([, init]) =>
            init?.method === 'POST' &&
            (init.body as string).includes('nginx:1'),
        ),
      ).toBe(true)
    })
  })

  it('edits a pending deploy and sends only the changed field', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve(
            url.endsWith('/deploy-freeze')
              ? { windows: [], status: { frozen: false } }
              : init?.method === 'PATCH'
                ? {}
                : [
                    {
                      id: 's3',
                      service_name: 'shop',
                      kind: 'image',
                      image: 'nginx:2',
                      run_at: '2099-01-01T00:00:00Z',
                      status: 'pending',
                      created_at: '2026-01-01T00:00:00Z',
                      updated_at: '2026-01-02T00:00:00.123456Z',
                    },
                  ],
          ),
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <ScheduledDeploysList appName="shop" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    const image = await screen.findByLabelText('Image')
    expect(image).toHaveValue('nginx:2')
    await userEvent.clear(image)
    await userEvent.type(image, 'nginx:3')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      const patch = fetchMock.mock.calls.find(
        ([, init]) => init?.method === 'PATCH',
      )
      expect(patch?.[0]).toContain('/scheduled-deploys/s3')
      expect(JSON.parse(patch?.[1]?.body as string)).toEqual({
        image: 'nginx:3',
        updated_at: '2026-01-02T00:00:00.123456Z',
      })
    })
  })

  it('asks to confirm the image before changing the time of a deploy someone else scheduled', async () => {
    const bodies: Record<string, string>[] = []
    const reply = (status: number, body: unknown) =>
      Promise.resolve({
        ok: status < 400,
        status,
        headers: new Headers(),
        json: () => Promise.resolve(body),
      })
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'PATCH') {
          bodies.push(JSON.parse(init.body as string) as Record<string, string>)
          return bodies.length === 1
            ? reply(409, {
                error: 'someone else scheduled this deploy',
                code: 'schedule_target_required',
              })
            : reply(200, {})
        }
        if (url.endsWith('/deploy-freeze')) {
          return reply(200, { windows: [], status: { frozen: false } })
        }
        return reply(200, [
          {
            id: 's4',
            service_name: 'shop',
            kind: 'image',
            image: 'nginx:2',
            run_at: new Date(Date.now() + 86_400_000).toISOString(),
            status: 'pending',
            created_at: '2026-01-01T00:00:00Z',
            updated_at: '2026-01-02T00:00:00.123456Z',
          },
        ])
      }),
    )
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <ScheduledDeploysList appName="shop" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    const day = new Date(Date.now() + 2 * 86_400_000).toISOString().slice(0, 10)
    fireEvent.change(
      await screen.findByLabelText(smartDeployEn.schedule.whenLabel),
      { target: { value: `${day}T03:00` } },
    )
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText(smartDeployEn.schedule.edit.confirmTarget)
    expect(bodies[0]).not.toHaveProperty('image')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(bodies).toHaveLength(2)
    })
    expect(bodies[1]?.image).toBe('nginx:2')
    expect(bodies[1]?.run_at).toBe(bodies[0]?.run_at)
  })
})
