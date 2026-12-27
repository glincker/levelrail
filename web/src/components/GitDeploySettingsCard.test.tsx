import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { GitDeploySettingsCard } from './GitDeploySettingsCard'
import { createTestQueryClient } from '@/test/testQueryClient'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import gitSource from '../locales/en/gitSource.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { gitSource } },
})

function jsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

function urlOf(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input
  if (input instanceof URL) return input.toString()
  return input.url
}

const source = {
  service_name: 'web',
  repo_url: 'https://github.com/o/r',
  branch: 'main',
  build_type: 'dockerfile',
  trigger_mode: 'push',
  has_token: false,
  webhook_url: '/hook',
  preview_enabled: false,
  post_pr_comments: false,
  deploy_paths: ['src/**'],
  deploy_paths_ignore: [],
  report_status: true,
  created_at: '',
  updated_at: '',
}

function renderCard() {
  const queryClient = createTestQueryClient()
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={queryClient}>
        <GitDeploySettingsCard appName="web" />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('GitDeploySettingsCard', () => {
  let puts: unknown[]
  let connected: boolean

  beforeEach(() => {
    puts = []
    connected = true
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = urlOf(input)
        if (url.endsWith('/deploy-settings') && init?.method === 'PUT') {
          const body = JSON.parse(init.body as string) as Record<
            string,
            unknown
          >
          puts.push(body)
          return Promise.resolve(jsonResponse({ ...body }))
        }
        if (url.endsWith('/git-source')) {
          return Promise.resolve(
            connected ? jsonResponse(source) : jsonResponse({}, 404),
          )
        }
        return Promise.resolve(jsonResponse({}, 404))
      }),
    )
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('renders nothing when no git source is connected', async () => {
    connected = false
    renderCard()
    await waitFor(() => expect(fetch).toHaveBeenCalled())
    expect(screen.queryByText(/Deploy filters/)).toBeNull()
  })

  it('saves edited globs and the reporting switch', async () => {
    const user = userEvent.setup()
    renderCard()
    const ignore = await screen.findByRole('textbox', {
      name: /Skip when only these change/,
    })
    const save = screen.getByRole('button', { name: 'Save' })
    expect((save as HTMLButtonElement).disabled).toBe(true)

    await user.type(ignore, 'docs/**{Enter}**/*.md')
    await user.click(screen.getByRole('switch', { name: /Report deploys/ }))
    await user.click(save)

    await waitFor(() => expect(puts).toHaveLength(1))
    expect(puts[0]).toEqual({
      deploy_paths: ['src/**'],
      deploy_paths_ignore: ['docs/**', '**/*.md'],
      report_status: false,
    })
  })

  it('warns before unsaved globs are lost', async () => {
    const user = userEvent.setup()
    renderCard()
    const ignore = await screen.findByRole('textbox', {
      name: /Skip when only these change/,
    })
    const leave = () => {
      const event = new Event('beforeunload', { cancelable: true })
      window.dispatchEvent(event)
      return event.defaultPrevented
    }
    await user.type(ignore, '{Enter}')
    expect(leave()).toBe(false)
    await user.type(ignore, 'docs/**')
    expect(leave()).toBe(true)
  })

  it('shows why a push was skipped next to the dependency filter', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) =>
        Promise.resolve(
          jsonResponse(
            urlOf(input).endsWith('/decisions')
              ? [
                  {
                    commit_sha: 'abcdef1234567',
                    ref: 'main',
                    rebuild: false,
                    code: 'unrelated',
                    reason: 'skipped: nothing this app depends on changed',
                    created_at: '2026-01-01T00:00:00Z',
                  },
                ]
              : { ...source, dependency_filter: true },
          ),
        ),
      ),
    )
    renderCard()
    expect(
      await screen.findByText('skipped: nothing this app depends on changed'),
    ).toBeInTheDocument()
    expect(await screen.findByText('Skipped')).toBeInTheDocument()
  })
})
