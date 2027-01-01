import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ImportExportDialog } from './ImportExportDialog'
import { renderDns } from './dnsTestUtils'
import { oversizedFile, unreadableFile } from '../../test/badFiles'

describe('ImportExportDialog', () => {
  it('keeps the zone text and says why a file was not loaded', async () => {
    renderDns(
      <ImportExportDialog zone="z1" zoneName="example.com" onClose={vi.fn()} />,
    )
    const box = screen.getByRole('textbox')
    fireEvent.change(box, { target: { value: 'kept' } })
    for (const [file, message] of [
      [oversizedFile('big.zone'), 'big.zone is too large to read here.'],
      [unreadableFile('gone.zone'), 'gone.zone could not be read.'],
    ] as const) {
      fireEvent.change(screen.getByLabelText('File'), {
        target: { files: [file] },
      })
      await screen.findByText(message)
      expect(box).toHaveValue('kept')
    }
  })

  it('keeps pasted zone text on an outside press', () => {
    const onClose = vi.fn()
    renderDns(
      <ImportExportDialog zone="z1" zoneName="example.com" onClose={onClose} />,
    )
    fireEvent.change(screen.getByRole('textbox'), {
      target: { value: 'www 300 IN A 203.0.113.10' },
    })

    fireEvent.pointerDown(document.body)
    fireEvent.click(document.body)

    expect(onClose).not.toHaveBeenCalled()
  })
})
