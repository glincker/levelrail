import { useState } from 'react'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { DatabaseExplorerPanel } from './DatabaseExplorerPanel'

vi.mock('../../queries/databases', () => ({
  useDatabase: () => ({ data: { engine: 'postgres' } }),
}))
vi.mock('./ExplorerStatusStrip', () => ({ ExplorerStatusStrip: () => null }))
vi.mock('./SchemaExplorer', () => ({
  SchemaExplorer: ({ databaseName }: { databaseName: string }) => {
    const [first] = useState(databaseName)
    return <p>state of {first}</p>
  },
}))

describe('DatabaseExplorerPanel', () => {
  it('drops explorer state when the database changes', () => {
    const view = render(<DatabaseExplorerPanel databaseName="shop" />, {
      wrapper: AllI18n,
    })
    view.rerender(<DatabaseExplorerPanel databaseName="blog" />)

    expect(screen.getByText('state of blog')).toBeInTheDocument()
  })
})
