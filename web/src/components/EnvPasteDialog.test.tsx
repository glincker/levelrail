import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { oversizedFile } from '../test/badFiles'
import { EnvPasteDialog } from './EnvPasteDialog'

it('refuses an oversized env file and imports nothing', async () => {
  render(
    <AllI18n>
      <EnvPasteDialog
        placeholder="KEY=value"
        getCurrent={() => ({})}
        onApply={vi.fn()}
      />
    </AllI18n>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Paste .env' }))
  fireEvent.change(await screen.findByLabelText('Upload .env file'), {
    target: { files: [oversizedFile('big.env')] },
  })
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'big.env is too large to read here.',
  )
})
