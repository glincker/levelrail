import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EmergencyLockCard } from './EmergencyLockCard'
import emergencyEn from '../../locales/en/emergencyLock.json'
import envEditorEn from '../../locales/en/envEditor.json'
import commonEn from '../../locales/en/common.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['emergencyLock', 'envEditor', 'common'],
  defaultNS: 'emergencyLock',
  resources: {
    en: {
      emergencyLock: emergencyEn,
      envEditor: envEditorEn,
      common: commonEn,
    },
  },
  interpolation: { escapeValue: false },
})

vi.mock('@/components/HelpLink', () => ({
  HelpLink: ({ label, path }: { label: string; path: string }) => (
    <a href={path}>{label}</a>
  ),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

function res(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

interface Server {
  locked: boolean
  posts: string[]
  lockStatus: number
  stepUpDone: boolean
}

function stubServer(server: Server) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      if (input === '/api/v1/users') return Promise.resolve(res([]))
      if (input === '/api/v1/auth/step-up' && method === 'GET') {
        return Promise.resolve(
          res({ methods: ['password'], grant_ttl_seconds: 300 }),
        )
      }
      if (input === '/api/v1/auth/step-up') {
        server.stepUpDone = true
        return Promise.resolve(res({}))
      }
      if (input === '/api/v1/security/emergency-lock' && method === 'GET') {
        return Promise.resolve(
          server.locked
            ? res({
                locked: true,
                reason: 'leaked token',
                locked_by: 'u1',
                locked_at: '2026-11-30T10:00:00Z',
              })
            : res({ locked: false }),
        )
      }
      if (method === 'POST') {
        if (!server.stepUpDone) {
          return Promise.resolve(
            res({ error: 'confirm', code: 'step_up_required' }, 403),
          )
        }
        server.posts.push(
          `${input} ${typeof init?.body === 'string' ? init.body : ''}`,
        )
        server.locked = input.endsWith('emergency-lock')
        return Promise.resolve(
          res(
            {
              locked: true,
              sessions_revoked: 3,
              session_revoke_failures: 1,
              tokens_revoked: 2,
              token_revoke_failures: 0,
              internal_tokens_kept: 1,
            },
            server.lockStatus,
          ),
        )
      }
      return Promise.resolve(res({}))
    }),
  )
}

function renderCard() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <EmergencyLockCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('EmergencyLockCard', () => {
  it('keeps confirm off until LOCK and a reason are typed, then runs the step-up and reports a partial result', async () => {
    const server: Server = {
      locked: false,
      posts: [],
      lockStatus: 207,
      stepUpDone: false,
    }
    stubServer(server)
    const user = userEvent.setup()
    renderCard()

    const open = await screen.findByRole('button', {
      name: 'Lock this instance',
    })
    await waitFor(() => {
      expect(open).toBeEnabled()
    })
    await user.click(open)

    const dialog = await screen
      .findByRole('alertdialog')
      .catch(() => screen.findByRole('dialog'))
    expect(
      within(dialog).getByText('This session stays signed in.'),
    ).toBeInTheDocument()
    expect(
      within(dialog).getByText('Rollbacks and health restarts keep working.'),
    ).toBeInTheDocument()
    const confirm = within(dialog).getByRole('button', { name: 'Lock now' })
    expect(confirm).toBeDisabled()
    await user.type(
      within(dialog).getByLabelText('Type LOCK to confirm'),
      'LOCK',
    )
    expect(confirm).toBeDisabled()
    await user.type(within(dialog).getByLabelText('Reason'), 'leaked token')
    expect(confirm).toBeEnabled()
    await user.click(confirm)

    const stepUp = await screen.findByLabelText('Password')
    await user.type(stepUp, 'hunter2')
    await user.click(screen.getByRole('button', { name: 'Confirm' }))

    await waitFor(() => {
      expect(server.posts).toHaveLength(1)
    })
    expect(
      JSON.parse((server.posts[0] ?? '').split(' ').slice(1).join(' ')),
    ).toEqual({
      confirm: 'LOCK',
      reason: 'leaked token',
    })
    expect(
      await screen.findByText(
        /1 session removals and 0 token revocations failed/,
      ),
    ).toBeInTheDocument()
  })

  it('offers to lift the lock and shows who locked it and why', async () => {
    stubServer({ locked: true, posts: [], lockStatus: 200, stepUpDone: false })
    renderCard()
    expect(
      await screen.findByRole('button', { name: 'Lift the lock' }),
    ).toBeInTheDocument()
    expect(screen.getByText(/Locked by u1 on/)).toBeInTheDocument()
    expect(screen.getByText('Reason: leaked token')).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Emergency access guide' }),
    ).toHaveAttribute('href', '/emergency-access#emergency-lock')
  })
})
