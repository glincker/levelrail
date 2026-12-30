import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { pasteInto } from '@/test/pasteInto'
import { createTestQueryClient } from '@/test/testQueryClient'
import { CreateRegistryCredentialDialog } from './CreateRegistryCredentialDialog'

vi.mock('../hooks/useBrand', () => ({
  useBrand: () => ({ Name: 'Test', ShortName: 'test' }),
}))
vi.mock('./registry/GitTokenLogin', () => ({ GitTokenLogin: () => null }))
vi.mock('../queries/useBackupTargetFields', () => ({
  useRegistryCredentialFields: () => ({
    label: (_id: string, fallback: string) => fallback,
  }),
}))

const value = (id: string) =>
  document.querySelector<HTMLInputElement>(`#registry-credential-${id}`)?.value

function open() {
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <CreateRegistryCredentialDialog />
      </QueryClientProvider>
    </AllI18n>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Add credential' }))
}

describe('CreateRegistryCredentialDialog paste', () => {
  it('fills from a docker login line and undoes', () => {
    open()
    pasteInto(
      'Paste a docker login',
      'docker login registry.gitlab.com -u me -p hunter2secret',
    )
    expect(value('username')).toBe('me')
    expect(value('password')).toBe('hunter2secret')
    expect(value('name')).toBe('gitlab')
    expect(document.body.textContent).not.toContain('hunter2secret')
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(value('username')).toBe('')
    expect(value('password')).toBe('')
    expect(value('name')).toBe('ghcr')
  })

  it('changes nothing for unknown text', () => {
    open()
    pasteInto('Paste a docker login', 'hello')
    expect(screen.getByText(/Not recognized/)).toBeTruthy()
    expect(value('name')).toBe('ghcr')
  })
})
