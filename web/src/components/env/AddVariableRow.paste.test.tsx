import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { AddVariableRow } from './AddVariableRow'

function paste(text: string, onPasteBlock = vi.fn()) {
  renderWithQueryI18n(
    <AddVariableRow
      existingKeys={new Set()}
      secretsConfigured
      onAdd={vi.fn()}
      onCancel={vi.fn()}
      onPasteBlock={onPasteBlock}
    />,
  )
  fireEvent.paste(screen.getByLabelText('New variable name'), {
    clipboardData: { getData: () => text },
  })
  return onPasteBlock
}

describe('AddVariableRow paste', () => {
  it('splits one assignment and masks a sensitive value', () => {
    const block = paste('API_TOKEN=abc')
    expect(screen.getByLabelText('New variable name')).toHaveValue('API_TOKEN')
    const value = screen.getByLabelText('New variable value')
    expect(value).toHaveValue('abc')
    expect(value).toHaveAttribute('type', 'password')
    expect(block).not.toHaveBeenCalled()
  })

  it('hands a block to the editor', () => {
    expect(paste('A=1\nB=2')).toHaveBeenCalledWith('A=1\nB=2')
  })
})

describe('AddVariableRow phone keyboards', () => {
  it('leaves the name and value as typed', () => {
    paste('A_TOKEN=abc')
    for (const label of ['New variable name', 'New variable value']) {
      const input = screen.getByLabelText(label)
      expect(input).toHaveAttribute('autocapitalize', 'off')
      expect(input).toHaveAttribute('autocorrect', 'off')
      expect(input).toHaveAttribute('spellcheck', 'false')
    }
  })
})
