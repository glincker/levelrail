import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ForwarderEditor } from './ForwarderEditor'
import { renderWithProviders } from './testUtils'
import type { Forwarder } from '../../queries/domainPolicyTypes'

const broad: Forwarder = {
  match: { kind: 'prefix', path: '/' },
  action: 'app',
  app: 'web',
}
const narrow: Forwarder = {
  match: { kind: 'prefix', path: '/api' },
  action: 'app',
  app: 'api',
}
const shadow =
  'forwarder 2 (paths under /api) never matches: forwarder 1 (paths under /) comes first and takes every such request'

function renderEditor(
  rules: Forwarder[],
  warnings: string[],
  onChange = vi.fn(),
) {
  renderWithProviders(
    <ForwarderEditor
      rules={rules}
      warnings={warnings}
      onChange={onChange}
      errors={{}}
      apps={['api', 'web']}
      max={5}
    />,
  )
  return onChange
}

describe('ForwarderEditor shadow warnings', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('flags the dead rule in plain words and moves it above the blocker', async () => {
    const onChange = renderEditor([broad, narrow], [shadow])
    const dead = screen.getByRole('listitem', { name: 'Forwarder 2' })
    expect(dead).toHaveTextContent(
      'This rule never runs: forwarder 1 takes every request it matches.',
    )
    expect(
      screen.getByRole('listitem', { name: 'Forwarder 1' }),
    ).not.toHaveTextContent('never runs')

    await userEvent.click(
      screen.getByRole('button', { name: 'Move above forwarder 1' }),
    )
    expect(onChange).toHaveBeenCalledWith([narrow, broad])
  })

  it('offers no move for a duplicate rule, since moving cannot help', () => {
    renderEditor([narrow, { ...narrow, app: 'web' }], [shadow])
    expect(
      screen.getByRole('listitem', { name: 'Forwarder 2' }),
    ).toHaveTextContent('matches the same requests as forwarder 1')
    expect(screen.queryByRole('button', { name: /Move above/ })).toBeNull()
  })

  it('keeps unknown or out of range warnings as written, with no fix', () => {
    renderEditor([broad], [shadow, 'something new from the server'])
    expect(screen.getByText(shadow)).toBeInTheDocument()
    expect(
      screen.getByText('something new from the server'),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Move above/ })).toBeNull()
  })
})
