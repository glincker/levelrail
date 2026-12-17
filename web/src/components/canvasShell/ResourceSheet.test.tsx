import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

vi.mock('../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (k: string) => k,
}))
vi.mock('../../queries/databases', () => ({
  useDatabase: () => ({ data: { engine: 'mysql' } }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    to,
    children,
    ...rest
  }: {
    to: string
    children: React.ReactNode
  }) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
  useNavigate: () => vi.fn(),
  useSearch: () => ({}),
}))

import { ResourceSheet } from './ResourceSheet'
import {
  classicPathFor,
  parseSheetTab,
  sheetTabsFor,
} from './resourceSheetTabs'

describe('resourceSheetTabs', () => {
  it('hides extensions unless the engine is postgres', () => {
    const db = { kind: 'database', name: 'pg' } as const
    expect(sheetTabsFor(db, 'mysql')).not.toContain('extensions')
    expect(sheetTabsFor(db, 'postgres')).toContain('extensions')
  })
  it('falls back to the first tab and builds classic paths', () => {
    const app = { kind: 'app', name: 'web' } as const
    expect(parseSheetTab(app, 'nope')).toBe('overview')
    expect(classicPathFor(app, 'console')).toBeUndefined()
    expect(classicPathFor(app, 'variables')).toBeUndefined()
  })
})

vi.mock('../databases/tabs/DataTab', () => ({
  DataTab: ({ name }: { name: string }) => <div>data body {name}</div>,
}))

describe('ResourceSheet', () => {
  it('mounts the data explorer body for a database data tab', async () => {
    render(
      <ResourceSheet
        node={{ kind: 'database', name: 'db1' }}
        tab="data"
        onTab={vi.fn()}
        onClose={vi.fn()}
      />,
    )
    expect(await screen.findByText('data body db1')).toBeTruthy()
    expect(screen.queryByRole('link', { name: 'sheet.openClassic' })).toBeNull()
  })
})
