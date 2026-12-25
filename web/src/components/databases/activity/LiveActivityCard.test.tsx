import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import dbActivity from '../../../locales/en/dbActivity.json'
import LiveActivityCard from './LiveActivityCard'
import { TimeoutGuard } from './TimeoutGuard'

const state = vi.hoisted(() => ({
  error: null as Error | null,
  mutate: vi.fn(),
}))

vi.mock('../../../queries/databaseSessions', () => ({
  useDatabaseSessions: () => ({
    data: {
      sessions: [],
      tree: [],
      by_app: [],
      max_connections: 100,
      used_connections: 5,
      access: {
        blind_spots: [{ locks: 'row', cause: 'no_grant', detail: 'denied' }],
        missing_grants: [],
      },
      truncated: false,
      may_act: true,
      poll_seconds: 5,
    },
    error: state.error,
    isLoading: false,
  }),
  useSessionsDiagnosis: () => ({
    data: {
      diagnosis: {
        status: 'unknown',
        waiting: 0,
        top_app_connections: 0,
        used_percent: 5,
      },
      timeouts: [{ name: 'a_timeout', current: '', suggested: '1' }],
      other_changes_staged: false,
      pooler_suggested: false,
      may_act: true,
    },
    error: null,
  }),
  useSetSessionTimeouts: () => ({
    mutate: state.mutate,
    reset: vi.fn(),
    isPending: false,
    error: null,
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { dbActivity } },
  defaultNS: 'dbActivity',
  interpolation: { escapeValue: false },
})

beforeEach(() => {
  state.error = null
  state.mutate.mockClear()
})

describe('LiveActivityCard', () => {
  it('says that blocking is unknown and why, and offers no timeouts', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <LiveActivityCard databaseName="pg" engine="mysql" />
      </I18nextProvider>,
    )
    expect(screen.getByRole('status')).toHaveTextContent(/It is unknown/)
    expect(screen.getByText(/no right to read them.*denied/)).toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'Set session timeouts' }),
    ).toBeNull()
  })

  it('shows a new error next to older data', () => {
    state.error = new Error('all connections are in use')
    render(
      <I18nextProvider i18n={i18n}>
        <LiveActivityCard databaseName="pg" engine="mysql" />
      </I18nextProvider>,
    )
    expect(screen.getByRole('alert')).toHaveTextContent(
      'all connections are in use',
    )
  })
})

describe('TimeoutGuard', () => {
  const open = () => {
    render(
      <I18nextProvider i18n={i18n}>
        <TimeoutGuard
          databaseName="pg"
          otherStaged={false}
          timeouts={[
            { name: 'idle_timeout', current: '', suggested: '300000' },
            {
              name: 'statement_timeout',
              current: '',
              suggested: '60000',
              optional: true,
            },
          ]}
        />
      </I18nextProvider>,
    )
    fireEvent.click(
      screen.getByRole('button', { name: 'Set session timeouts' }),
    )
  }
  const sent = () =>
    (state.mutate.mock.calls[0]?.[0] as { name: string }[]).map((c) => c.name)

  it('leaves the optional timeout out unless it is ticked', () => {
    open()
    expect(screen.getByText(/including migrations/)).toBeVisible()
    expect(screen.getByRole('checkbox')).not.toBeChecked()
    fireEvent.click(screen.getByRole('button', { name: 'Apply and restart' }))
    expect(sent()).toEqual(['idle_timeout'])
  })

  it('adds the optional timeout when it is ticked', () => {
    open()
    fireEvent.click(screen.getByRole('checkbox'))
    fireEvent.click(screen.getByRole('button', { name: 'Apply and restart' }))
    expect(sent()).toEqual(['idle_timeout', 'statement_timeout'])
  })
})
