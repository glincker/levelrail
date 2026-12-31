import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { pasteInto } from '@/test/pasteInto'
import { createTestQueryClient } from '@/test/testQueryClient'
import { EmailProviderPanel } from './EmailProviderPanel'

const field = (label: string) =>
  screen.getByLabelText<HTMLInputElement>(label, { exact: true })

function open() {
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <EmailProviderPanel
          role="primary"
          sharedFrom=""
          sesRegions={[]}
          onClose={vi.fn()}
        />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('EmailProviderPanel paste', () => {
  it('fills the SMTP fields and undoes', () => {
    open()
    pasteInto(
      'Paste SMTP settings',
      'smtp://me:hunter2secret@smtp.example.com:587',
    )
    expect(field('Host').value).toBe('smtp.example.com')
    expect(field('Username').value).toBe('me')
    expect(document.body.textContent).not.toContain('hunter2secret')
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(field('Host').value).toBe('')
    expect(field('Username').value).toBe('')
  })

  it('changes nothing for unknown text', () => {
    open()
    pasteInto('Paste SMTP settings', 'hello')
    expect(screen.getByText(/Not recognized/)).toBeTruthy()
    expect(field('Host').value).toBe('')
  })
})
