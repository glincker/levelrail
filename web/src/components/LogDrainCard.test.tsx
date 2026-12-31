import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AppDetail } from '../types/appDetail'
import { createTestQueryClient } from '@/test/testQueryClient'
import { LogDrainCard } from './LogDrainCard'
// Sets react-i18next's instance, so it must stay after the component imports.
import '@/test/allI18n'

function renderCard(drain?: AppDetail['log_drain']) {
  const fetchMock = vi.fn((_input: RequestInfo | URL, init?: RequestInit) =>
    Promise.resolve({
      ok: true,
      status: 200,
      json: () =>
        Promise.resolve(
          init?.body
            ? {
                app_name: 'web',
                ...(JSON.parse(init.body as string) as object),
                header_value: undefined,
                header_set: true,
              }
            : { id: 'x', fields: [] },
        ),
    } as unknown as Response),
  )
  vi.stubGlobal('fetch', fetchMock)
  const app = { name: 'web', log_drain: drain } as unknown as AppDetail
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <LogDrainCard app={app} />
    </QueryClientProvider>,
  )
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('LogDrainCard auth header', () => {
  it('sends the header name and value and keeps the value out of the page', async () => {
    const fetchMock = renderCard()
    const user = userEvent.setup()

    await user.type(
      screen.getByPlaceholderText(/collector.example.com/),
      'https://c.example.com/in',
    )
    await user.click(
      screen.getByRole('button', { name: 'Advanced: auth header (2 fields)' }),
    )
    await user.type(
      await screen.findByPlaceholderText('Authorization'),
      'Authorization',
    )
    await user.type(
      document.getElementById('log-drain-header-value') as HTMLElement,
      'Bearer s3cret',
    )
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const put = fetchMock.mock.calls.find(
        ([, init]) => init?.method === 'PUT',
      )
      expect(put).toBeDefined()
      const body = JSON.parse((put?.[1] as RequestInit).body as string) as {
        header_name: string
        header_value: string
      }
      expect(body.header_name).toBe('Authorization')
      expect(body.header_value).toBe('Bearer s3cret')
    })
    await waitFor(() => {
      expect(document.body.textContent).not.toContain('s3cret')
    })
  })
})

describe('LogDrainCard partial update', () => {
  const drain = {
    type: 'http' as const,
    target: 'https://c.example.com/in',
    enabled: false,
    header_name: 'Authorization',
    header_set: true,
  }

  async function putAfter(name: RegExp, role: 'button' | 'switch') {
    const fetchMock = renderCard(drain)
    await userEvent.setup().click(screen.getByRole(role, { name }))
    return await waitFor(() => {
      const put = fetchMock.mock.calls.find(
        ([, init]) => init?.method === 'PUT',
      )
      if (!put) throw new Error('no PUT yet')
      return {
        url: put[0] as string,
        body: JSON.parse(put[1]?.body as string) as unknown,
      }
    })
  }

  it('toggles without resending the stored target', async () => {
    const put = await putAfter(/log drain enabled/i, 'switch')
    expect(put.url).toContain('keep_unset=true')
    expect(put.body).toEqual({ enabled: true })
  })

  it('saves an untouched form without changing anything', async () => {
    const put = await putAfter(/^update$/i, 'button')
    expect(put.body).toEqual({})
  })
})

describe('LogDrainCard splunk', () => {
  it('sends only the new token for a stored splunk drain and never shows it', async () => {
    const fetchMock = renderCard({
      type: 'splunk',
      target: 'https://splunk.example.com:8088',
      enabled: true,
      index: 'main',
      token_set: true,
    })
    const user = userEvent.setup()

    await user.type(
      document.getElementById('log-drain-token') as HTMLElement,
      'hec-s3cret',
    )
    await user.click(screen.getByRole('button', { name: 'Update' }))

    await waitFor(() => {
      const put = fetchMock.mock.calls.find(
        ([, init]) => init?.method === 'PUT',
      )
      expect(put).toBeDefined()
      const body = JSON.parse((put?.[1] as RequestInit).body as string) as {
        token: string
        target?: string
        index?: string
      }
      expect(body.token).toBe('hec-s3cret')
      expect(body.target).toBeUndefined()
      expect(body.index).toBeUndefined()
    })
    await waitFor(() => {
      expect(document.body.textContent).not.toContain('hec-s3cret')
    })
  })
})

describe('LogDrainCard elasticsearch', () => {
  it('sends only the changed username and credential for a stored drain', async () => {
    const fetchMock = renderCard({
      type: 'elasticsearch',
      target: 'https://search.example.com:9200',
      enabled: true,
      index: 'app-logs-{date}',
      token_set: true,
    })
    const user = userEvent.setup()

    await user.type(
      document.getElementById('log-drain-username') as HTMLElement,
      'elastic',
    )
    await user.type(
      document.getElementById('log-drain-token') as HTMLElement,
      'es-s3cret',
    )
    await user.click(screen.getByRole('button', { name: 'Update' }))

    await waitFor(() => {
      const put = fetchMock.mock.calls.find(
        ([, init]) => init?.method === 'PUT',
      )
      expect(put).toBeDefined()
      const body = JSON.parse((put?.[1] as RequestInit).body as string) as {
        token: string
        username: string
        target?: string
        index?: string
      }
      expect(body.token).toBe('es-s3cret')
      expect(body.username).toBe('elastic')
      expect(body.target).toBeUndefined()
      expect(body.index).toBeUndefined()
    })
    await waitFor(() => {
      expect(document.body.textContent).not.toContain('es-s3cret')
    })
  })
})

describe('LogDrainCard removal', () => {
  it('sends no request before the removal is confirmed', async () => {
    const fetchMock = renderCard({
      type: 'http',
      target: 'https://c.example.com/in',
      enabled: true,
    })
    const user = userEvent.setup()
    const deletes = () =>
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'DELETE')

    await user.click(screen.getByRole('button', { name: 'Remove' }))
    expect(deletes()).toHaveLength(0)

    await user.click(
      await screen.findByRole('button', { name: 'Remove drain' }),
    )
    await waitFor(() => {
      expect(deletes()).toHaveLength(1)
    })
  })
})

describe('LogDrainCard existing destinations', () => {
  function stubDestinations(apps: string[]) {
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve(
            input === '/api/v1/export/destinations' && !init?.method
              ? [
                  {
                    id: 'd1',
                    name: 'central',
                    kind: 'logs_loki',
                    enabled: true,
                    apps,
                  },
                ]
              : { id: 'x', fields: [] },
          ),
      } as unknown as Response),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <LogDrainCard app={{ name: 'web' } as unknown as AppDetail} />
      </QueryClientProvider>,
    )
    return fetchMock
  }

  it('says when an empty app list already covers this app', async () => {
    stubDestinations([])
    expect(await screen.findByText(/^Already sent to /)).toBeTruthy()
    expect(
      screen.queryByRole('button', { name: 'Send this app there too' }),
    ).toBeNull()
  })

  it('adds this app to a destination limited to others', async () => {
    const fetchMock = stubDestinations(['api'])
    await userEvent.click(
      await screen.findByRole('button', { name: 'Send this app there too' }),
    )
    await waitFor(() => {
      const patch = fetchMock.mock.calls.find(
        ([, init]) => init?.method === 'PATCH',
      )
      expect(JSON.parse(patch?.[1]?.body as string)).toEqual({
        apps: ['api', 'web'],
      })
    })
  })
})
