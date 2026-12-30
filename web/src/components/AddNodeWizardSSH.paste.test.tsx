import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { pasteInto } from '@/test/pasteInto'
import { createTestQueryClient } from '@/test/testQueryClient'
import { SSHEnrollFields } from './AddNodeWizardSSH'

const value = (id: string) =>
  document.querySelector<HTMLInputElement>(`#ssh-${id}`)?.value

function open() {
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <SSHEnrollFields onDone={vi.fn()} onBack={vi.fn()} />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('SSHEnrollFields paste', () => {
  it('fills host and port from a command and undoes', () => {
    open()
    pasteInto('Paste an SSH command', 'ssh root@203.0.113.9 -p 2222')
    expect(value('host')).toBe('203.0.113.9')
    expect(value('port')).toBe('2222')
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(value('host')).toBe('')
    expect(value('port')).toBe('22')
  })

  it('says why a jump host is refused and changes nothing', () => {
    open()
    pasteInto('Paste an SSH command', 'ssh -J bastion root@10.0.0.1')
    expect(screen.getByText(/change the route/)).toBeTruthy()
    expect(value('host')).toBe('')
  })
})
