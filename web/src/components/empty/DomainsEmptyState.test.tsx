import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { commandText } from '@/test/commandText'
import { renderInRouter } from '../../test/renderInRouter'
import { BrandContext } from '../../lib/brandContext'
import type { Brand } from '../../types/brand'
import { DomainsEmptyState, DOMAINS_CLI_ARGS } from './DomainsEmptyState'

const brand = { BinaryName: 'cli' } as Brand

function show(total: number) {
  return renderInRouter(
    <BrandContext.Provider value={brand}>
      <DomainsEmptyState total={total} onAdd={vi.fn()} />
    </BrandContext.Provider>,
  )
}

describe('domains empty state', () => {
  it('renders the add action and CLI command with no domains and no filter', async () => {
    await show(0)
    expect(screen.getByRole('button', { name: 'Add a domain' })).toBeTruthy()
    expect(
      screen.getByText(commandText(`cli ${DOMAINS_CLI_ARGS}`)),
    ).toBeTruthy()
  })

  it('renders nothing when domains exist but a filter hides them', async () => {
    await show(3)
    expect(screen.queryByRole('button', { name: 'Add a domain' })).toBeNull()
  })
})
