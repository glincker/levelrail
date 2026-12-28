import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { ServerSheetBody } from './ServerSheetBody'

vi.mock('@tanstack/react-router', () => ({
  Link: () => null,
  useNavigate: () => vi.fn(),
}))
vi.mock('../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('../LoadError', () => ({ LoadError: () => <p>load failed</p> }))
vi.mock('../../queries/apps', () => ({ useAppListOptional: () => ({}) }))
vi.mock('../../queries/nodes', () => ({
  useNodeListOptional: () => ({ isPending: false, isError: true }),
}))

describe('ServerSheetBody', () => {
  it('does not call a server missing when the list failed to load', () => {
    render(<ServerSheetBody id="n1" tab="apps" />)
    expect(screen.getByText('load failed')).toBeTruthy()
    expect(screen.queryByText('sheet.server.notFound')).toBeNull()
  })
})
