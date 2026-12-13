import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { GitBotIdentityCard } from './GitBotIdentityCard'
import { formatOverride, parseOverride } from './gitBotIdentityEntries'
import identityEn from '../../locales/en/gitBotIdentity.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['gitBotIdentity'],
  defaultNS: 'gitBotIdentity',
  resources: { en: { gitBotIdentity: identityEn } },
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

function setting(key: string, value: unknown, kind: string) {
  return { key, kind, value, default: value, category: 'deploys' }
}

function renderCard() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <GitBotIdentityCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('override entries', () => {
  it('round trips the server format and rejects malformed entries', () => {
    const o = parseOverride('acme/web=Acme Bot <bot@acme.test>')
    expect(o).toEqual({
      repo: 'acme/web',
      name: 'Acme Bot',
      email: 'bot@acme.test',
    })
    expect(formatOverride(o!)).toBe('acme/web=Acme Bot <bot@acme.test>')
    expect(parseOverride('acme/web')).toBeNull()
    expect(parseOverride('acme/web=NoEmail')).toBeNull()
  })
})

describe('GitBotIdentityCard', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('saves a changed author and a new per repository override', async () => {
    const puts: { url: string; body: string }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          puts.push({ url, body: init.body as string })
          return Promise.resolve(jsonRes({}))
        }
        return Promise.resolve(
          jsonRes({
            settings: [
              setting('git.author_name', 'levelrail-bot', 'string'),
              setting(
                'git.author_email',
                'levelrail-bot@users.noreply.github.com',
                'string',
              ),
              setting('git.author_overrides', [], 'string_list'),
            ],
            restart: { supported: false, pending_restart: false },
          }),
        )
      }),
    )
    const user = userEvent.setup()
    renderCard()

    const name = (await screen.findAllByLabelText('Name'))[0] as HTMLElement
    await user.clear(name)
    await user.type(name, 'Acme Bot')
    expect(screen.getByRole('button', { name: 'Add' })).toHaveProperty(
      'disabled',
      true,
    )
    await user.type(screen.getByLabelText('Repository'), 'acme/web')
    const names = screen.getAllByLabelText('Name')
    await user.type(names[1] as HTMLElement, 'Web Bot')
    const emails = screen.getAllByLabelText('Email')
    await user.type(emails[1] as HTMLElement, 'web@acme.test')
    await user.click(screen.getByRole('button', { name: 'Add' }))
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(puts).toHaveLength(2))
    expect(puts[0]?.url).toContain('git.author_name')
    expect(JSON.parse(puts[0]?.body ?? '')).toEqual({ value: 'Acme Bot' })
    expect(puts[1]?.url).toContain('git.author_overrides')
    expect(JSON.parse(puts[1]?.body ?? '')).toEqual({
      value: ['acme/web=Web Bot <web@acme.test>'],
    })
  })
})
