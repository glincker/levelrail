import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { aliasProblem } from '../lib/appAliases'
import { AppAliasesCard } from './AppAliasesCard'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

afterEach(() => vi.unstubAllGlobals())

describe('aliasProblem', () => {
  it('mirrors the server label rules', () => {
    expect(aliasProblem('Api.', [])).toBeNull()
    expect(aliasProblem('*.api', [])).toBe('wildcard')
    expect(aliasProblem('-bad', [])).toBe('label')
    expect(aliasProblem('api', ['api'])).toBe('duplicate')
  })
})

describe('AppAliasesCard', () => {
  it('lists aliases with a remove action', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ aliases: ['db', 'api'] })),
        ),
      ),
    )
    renderWithQueryI18n(<AppAliasesCard appName="web" />)
    expect(await screen.findByText('db')).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: /Remove/ })).toHaveLength(2)
  })
})
