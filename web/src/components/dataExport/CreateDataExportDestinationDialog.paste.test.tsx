import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { pasteInto } from '@/test/pasteInto'
import { createTestQueryClient } from '@/test/testQueryClient'
import { CreateDataExportDestinationDialog } from './CreateDataExportDestinationDialog'

const value = (id: string) =>
  document.querySelector<HTMLInputElement>(`#export-${id}`)?.value

function open() {
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <CreateDataExportDestinationDialog open onOpenChange={vi.fn()} />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('CreateDataExportDestinationDialog paste', () => {
  it('picks remote write from a block and undoes to the gallery', () => {
    open()
    pasteInto(
      'Paste exporter settings',
      'remote_write:\n- url: https://p.example.com/write\n  basic_auth:\n    username: me\n    password: hunter2secret',
    )
    expect(value('endpoint')).toBe('https://p.example.com/write')
    expect(value('rw-user')).toBe('me')
    expect(value('rw-key')).toBe('hunter2secret')
    expect(document.body.textContent).not.toContain('hunter2secret')
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(document.querySelector('#export-endpoint')).toBeNull()
  })

  it('changes nothing for unknown text', () => {
    open()
    pasteInto('Paste exporter settings', 'hello')
    expect(screen.getByText(/Not recognized/)).toBeTruthy()
    expect(document.querySelector('#export-endpoint')).toBeNull()
  })
})
