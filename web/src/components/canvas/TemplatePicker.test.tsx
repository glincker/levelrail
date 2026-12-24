import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import TemplatePicker from './TemplatePicker'

vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('../TemplateLogoTile', () => ({ TemplateLogoTile: () => null }))
vi.mock('../../queries/serviceTemplates', () => ({
  useServiceTemplates: () => ({
    data: [
      { id: 'it-tools', name: 'IT Tools', slogan: 'Handy', category: 'Dev' },
      { id: 'ghost', name: 'Ghost', slogan: 'Publishing', category: 'Blog' },
    ],
  }),
}))

it('finds a template by its id', () => {
  render(
    <TemplatePicker
      open
      onOpenChange={vi.fn()}
      suggest={(base) => base}
      validate={() => null}
      onAdd={vi.fn()}
    />,
  )
  fireEvent.change(
    screen.getByLabelText('templatePicker.search', { selector: 'input' }),
    {
      target: { value: 'it-tools' },
    },
  )
  expect(
    screen.getAllByRole('button', { name: /IT Tools/ })[0],
  ).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: /Ghost/ })).toBeNull()
})
