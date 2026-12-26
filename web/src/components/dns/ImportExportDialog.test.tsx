import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ImportExportDialog } from './ImportExportDialog'
import { renderDns } from './dnsTestUtils'

describe('ImportExportDialog', () => {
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
