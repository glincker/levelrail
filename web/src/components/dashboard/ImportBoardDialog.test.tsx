import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import dashboardEn from '../../locales/en/dashboard.json'
import commonEn from '../../locales/en/common.json'
import { ImportBoardDialog } from './ImportBoardDialog'
import { oversizedFile, unreadableFile } from '../../test/badFiles'

const preview = vi.hoisted(() => vi.fn())
vi.mock('@/queries/customDashboards', () => ({
  previewDashboardImport: preview,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dashboard'],
  defaultNS: 'dashboard',
  resources: { en: { dashboard: dashboardEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

function setup() {
  const onImport = vi.fn()
  render(
    <I18nextProvider i18n={i18n}>
      <ImportBoardDialog
        busy={false}
        onOpenChange={vi.fn()}
        onImport={onImport}
      />
    </I18nextProvider>,
  )
  return onImport
}

describe('ImportBoardDialog', () => {
  it('keeps the board text and says why a file was not loaded', async () => {
    preview.mockResolvedValue({ name: 'kept', widgets: [] })
    setup()
    const box = screen.getByLabelText('Paste YAML or JSON')
    fireEvent.change(box, { target: { value: 'kept' } })
    for (const [file, message] of [
      [oversizedFile('big.yaml'), 'big.yaml is too large to read here.'],
      [unreadableFile('gone.yaml'), 'gone.yaml could not be read.'],
    ] as const) {
      fireEvent.change(screen.getByLabelText('Dashboard file'), {
        target: { files: [file] },
      })
      await screen.findByText(message)
      expect(box).toHaveValue('kept')
    }
  })

  it('shows name, widget count and requires before saving', async () => {
    preview.mockResolvedValue({
      version: 1,
      name: 'AWS overview',
      requires: ['aws'],
      widgets: [{ id: 'a' }, { id: 'b' }],
    })
    const onImport = setup()
    const user = userEvent.setup()
    const submit = screen.getByRole('button', { name: 'Import' })
    expect(submit.hasAttribute('disabled')).toBe(true)
    await user.type(screen.getByLabelText('Paste YAML or JSON'), 'name: x')
    expect(await screen.findByText(/AWS overview/)).toBeTruthy()
    expect(screen.getByText(/2 widgets/)).toBeTruthy()
    expect(screen.getByText(/aws/)).toBeTruthy()
    await user.click(submit)
    expect(onImport).toHaveBeenCalledWith('name: x')
  })

  it('shows a schema error inline and blocks the import', async () => {
    preview.mockRejectedValue(new Error('invalid dashboard: nmae not allowed'))
    setup()
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Paste YAML or JSON'), 'nmae: x')
    expect(await screen.findByText(/nmae not allowed/)).toBeTruthy()
    expect(
      screen.getByRole('button', { name: 'Import' }).hasAttribute('disabled'),
    ).toBe(true)
  })
})
