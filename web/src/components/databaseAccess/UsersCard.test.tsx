import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { UsersCard } from './UsersCard'
import accessEn from '../../locales/en/databaseAccess.json'

const rotate = vi.fn()
const setLogin = vi.fn()

vi.mock('../../queries/databaseAccess', () => ({
  useDatabaseUsers: () => ({
    data: [
      {
        name: 'reporter',
        kind: 'user',
        can_login: true,
        expired: false,
        protected: false,
        connections: 0,
        connection_limit: 0,
      },
      {
        name: 'shop',
        kind: 'user',
        preset: 'app_database',
        can_login: true,
        expired: false,
        protected: false,
        connections: 0,
        connection_limit: 0,
      },
    ],
    isLoading: false,
    error: null,
  }),
  useRotateDatabaseUser: () => ({ mutate: rotate, isPending: false }),
  useSetDatabaseUserLogin: () => ({ mutate: setLogin, isPending: false }),
}))
vi.mock('./CreateUserDialog', () => ({ CreateUserDialog: () => null }))
vi.mock('./DeleteUserDialog', () => ({ DeleteUserDialog: () => null }))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['databaseAccess'],
  defaultNS: 'databaseAccess',
  resources: { en: { databaseAccess: accessEn } },
  interpolation: { escapeValue: false },
})

describe('UsersCard', () => {
  it('labels an app database login', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <UsersCard databaseName="main" onCredential={vi.fn()} />
      </I18nextProvider>,
    )
    expect(
      screen.getAllByText(accessEn.users.preset.app_database).length,
    ).toBeGreaterThan(0)
  })

  it('sends nothing until rotate and disable are confirmed', async () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <UsersCard databaseName="main" onCredential={vi.fn()} />
      </I18nextProvider>,
    )
    for (const [label, mutate] of [
      [accessEn.users.rotate, rotate],
      [accessEn.users.disable, setLogin],
    ] as const) {
      await userEvent.click(
        screen.getAllByRole('button', { name: label })[0] as HTMLElement,
      )
      expect(mutate).not.toHaveBeenCalled()
      const dialog = await screen.findByRole('alertdialog').catch(() => null)
      const scope = dialog ?? (await screen.findByRole('dialog'))
      const confirm = Array.from(scope.querySelectorAll('button')).find(
        (b) => b.textContent === label,
      )
      if (!confirm) throw new Error('no confirm button')
      await userEvent.click(confirm)
      expect(mutate).toHaveBeenCalledTimes(1)
      await userEvent.keyboard('{Escape}')
    }
  })
})
