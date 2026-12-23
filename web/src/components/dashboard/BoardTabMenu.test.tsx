import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import dashboardEn from '../../locales/en/dashboard.json'
import { BoardTabMenu, type BoardActions } from './BoardTabMenu'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dashboard'],
  defaultNS: 'dashboard',
  resources: { en: { dashboard: dashboardEn } },
  interpolation: { escapeValue: false },
})

function actions(over: Partial<BoardActions> = {}): BoardActions {
  return {
    editable: true,
    editing: false,
    busy: false,
    onEdit: vi.fn(),
    onRename: vi.fn(),
    onExport: vi.fn(),
    onDelete: vi.fn(),
    ...over,
  }
}

async function openMenu(board: BoardActions | null, onHide?: () => void) {
  const user = userEvent.setup()
  render(
    <I18nextProvider i18n={i18n}>
      <BoardTabMenu name="Ops" board={board} onHide={onHide} />
    </I18nextProvider>,
  )
  await user.click(screen.getByRole('button', { name: 'Actions for Ops' }))
  await screen.findByRole('menu')
  return user
}

describe('BoardTabMenu', () => {
  it.each([
    ['Edit board', 'onEdit'],
    ['Rename', 'onRename'],
    ['Delete', 'onDelete'],
  ] as const)('%s calls %s', async (label, handler) => {
    const board = actions()
    const user = await openMenu(board)
    await user.click(screen.getByRole('menuitem', { name: label }))
    expect(board[handler]).toHaveBeenCalledOnce()
  })

  it('hides edit, rename and delete on a read-only board', async () => {
    await openMenu(actions({ editable: false }))
    expect(
      screen.getByRole('menuitem', { name: 'Export as JSON' }),
    ).toBeTruthy()
    expect(screen.queryByRole('menuitem', { name: 'Rename' })).toBeNull()
    expect(screen.queryByRole('menuitem', { name: 'Delete' })).toBeNull()
  })

  it('offers only arranging on a built-in tab', async () => {
    await openMenu(null, vi.fn())
    expect(screen.getByRole('menuitem', { name: 'Hide tab' })).toBeTruthy()
    expect(
      screen.queryByRole('menuitem', { name: 'Export as JSON' }),
    ).toBeNull()
  })

  it('renders no caret when nothing applies', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <BoardTabMenu name="Start" board={null} />
      </I18nextProvider>,
    )
    expect(screen.queryByRole('button')).toBeNull()
  })
})
