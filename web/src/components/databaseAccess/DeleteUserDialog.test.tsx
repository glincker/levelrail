import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { DeleteUserDialog } from './DeleteUserDialog'
import accessEn from '../../locales/en/databaseAccess.json'

const drop = vi.fn()
const dropData = vi.fn()

vi.mock('../../queries/databaseAccess', () => ({
  useDeleteDatabaseUser: () => ({ mutate: drop, isPending: false }),
  useDeleteAppLogin: () => ({ mutate: dropData, isPending: false }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['databaseAccess'],
  defaultNS: 'databaseAccess',
  resources: { en: { databaseAccess: accessEn } },
  interpolation: { escapeValue: false },
})

describe('DeleteUserDialog', () => {
  it('drops an app database only after its name is typed', async () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <DeleteUserDialog
          databaseName="main"
          name="shop"
          appDatabase
          onClose={vi.fn()}
        />
      </I18nextProvider>,
    )
    await userEvent.click(screen.getByRole('checkbox'))
    const confirm = screen.getByRole('button', {
      name: accessEn.users.deleteDataConfirm,
    })
    expect(confirm).toBeDisabled()
    await userEvent.type(screen.getByRole('textbox'), 'shop')
    await userEvent.click(confirm)
    expect(dropData).toHaveBeenCalledWith('shop', expect.anything())
    expect(drop).not.toHaveBeenCalled()
  })
})
