import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../../test/NewSurfacesProviders'
import { jsonResponse } from '../../test/newSurfacesI18n'
import CopySettingsDialog from './CopySettingsDialog'

vi.mock('@tanstack/react-router', () => ({ useBlocker: vi.fn() }))

afterEach(() => {
  vi.unstubAllGlobals()
})

const fn = (name: string) => ({ name, image: 'x', port: 8080 })
const settings = (timeout: number) => ({
  request_timeout_seconds: timeout,
  max_concurrency: 0,
  memory_bytes: 0,
})

describe('CopySettingsDialog', () => {
  it('plans, then stops at a refusal and reports each function', async () => {
    const puts: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          puts.push(init?.body as string)
          return Promise.resolve(jsonResponse({ error: 'no' }, 403))
        }
        if (url.startsWith('/api/v1/functions?')) {
          return Promise.resolve(
            jsonResponse({ functions: [fn('src'), fn('one'), fn('two')] }),
          )
        }
        return Promise.resolve(
          jsonResponse(settings(url.includes('/src/') ? 45 : 0)),
        )
      }),
    )
    render(
      <NewSurfacesProviders>
        <CopySettingsDialog name="src" onClose={() => {}} />
      </NewSurfacesProviders>,
    )
    await userEvent.click(await screen.findByRole('checkbox', { name: 'one' }))
    await userEvent.click(screen.getByRole('checkbox', { name: 'two' }))
    await userEvent.click(screen.getByRole('button', { name: 'Show plan' }))
    await userEvent.click(
      await screen.findByRole('button', { name: 'Change functions (2)' }),
    )
    expect(await screen.findByText(/Not sent/)).toBeInTheDocument()
    expect(puts).toEqual(['{"request_timeout_seconds":45}'])
  })

  it('leaves a function whose swap does not fit and names what was half saved', async () => {
    const puts: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          puts.push(`${url} ${init?.body as string}`)
          return Promise.resolve(
            url.endsWith('/settings')
              ? jsonResponse({ error: 'no' }, 403)
              : jsonResponse({}),
          )
        }
        if (url.startsWith('/api/v1/functions?')) {
          return Promise.resolve(
            jsonResponse({ functions: [fn('src'), fn('one'), fn('two')] }),
          )
        }
        if (url.endsWith('/protection')) {
          return Promise.resolve(jsonResponse({ protected: false }))
        }
        if (url.startsWith('/api/v1/apps/')) {
          const swap = url.endsWith('/two') ? 512 : 0
          return Promise.resolve(
            jsonResponse({ resources: { swap_memory_bytes: swap } }),
          )
        }
        const source = url.includes('/src/')
        return Promise.resolve(
          jsonResponse({
            ...settings(source ? 45 : 0),
            memory_bytes: source ? 1024 : 0,
          }),
        )
      }),
    )
    render(
      <NewSurfacesProviders>
        <CopySettingsDialog name="src" onClose={() => {}} />
      </NewSurfacesProviders>,
    )
    await userEvent.click(await screen.findByRole('checkbox', { name: 'one' }))
    await userEvent.click(screen.getByRole('checkbox', { name: 'two' }))
    await userEvent.click(screen.getByRole('button', { name: 'Show plan' }))
    expect(await screen.findByText(/swap limit does not fit/)).toBeVisible()
    await userEvent.click(
      screen.getByRole('button', { name: 'Change functions (1)' }),
    )
    expect(
      await screen.findByText(/Saved anyway: Memory limit/),
    ).toBeInTheDocument()
    expect(puts).toEqual([
      '/api/v1/apps/one {"resources":{"swap_memory_bytes":0,"memory_bytes":1024}}',
      '/api/v1/functions/one/settings {"request_timeout_seconds":45}',
    ])
  })
})
