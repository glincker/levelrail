import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { DeployDiffPanel } from './DeployDiffPanel'
import type { DeployCompare } from '../types/deployCompare'

const side = { is_current: false, image: 'a' }
const compare: DeployCompare = {
  service_name: 'web',
  from: side,
  to: side,
  changes: [
    { field: 'image', from: 'a:1', to: 'a:2' },
    { field: 'replicas', from: '1', to: '3' },
  ],
  env_changes: [
    {
      key: 'LOG_LEVEL',
      kind: 'literal',
      status: 'changed',
      from: 'info',
      to: 'debug',
    },
    {
      key: 'API_TOKEN',
      kind: 'secret',
      status: 'changed',
      from: 'hunter2',
      to: 'hunter3',
    },
    { key: 'DB_URL', kind: 'database', status: 'added', to: 'postgres://x' },
  ],
  unsnapshotted_fields: [],
  note: '',
}

describe('DeployDiffPanel', () => {
  it('shows image, config and env in one view and masks secret and database values', () => {
    render(<DeployDiffPanel compare={compare} />)
    expect(screen.getByText('a:2')).toBeTruthy()
    expect(screen.getByText('debug')).toBeTruthy()
    expect(screen.getByText('API_TOKEN')).toBeTruthy()
    expect(screen.queryByText('hunter2')).toBeNull()
    expect(screen.queryByText('hunter3')).toBeNull()
    expect(screen.queryByText('postgres://x')).toBeNull()
  })

  it('shows no empty from-to pair for an added literal key', () => {
    const c: DeployCompare = {
      ...compare,
      changes: [],
      env_changes: [{ key: 'QA_MODE', kind: 'literal', status: 'added' }],
    }
    render(<DeployDiffPanel compare={c} />)
    expect(screen.getByText('QA_MODE')).toBeTruthy()
    expect(screen.queryByText(/none/i)).toBeNull()
  })

  it('links each group from the summary strip', () => {
    render(<DeployDiffPanel compare={compare} />)
    const links = screen.getAllByRole('link').map((a) => a.getAttribute('href'))
    expect(links).toEqual(['#diff-image', '#diff-config', '#diff-env'])
  })
})

describe('DeployDiffPanel empty and long values', () => {
  it('says No changes for an empty diff', () => {
    render(
      <DeployDiffPanel
        compare={{ ...compare, changes: [], env_changes: [] }}
      />,
    )
    expect(screen.getByRole('status').textContent).toBe('diff.noChanges')
  })

  it('shows the full value and offers a copy button', () => {
    render(<DeployDiffPanel compare={compare} />)
    expect(screen.getAllByText('a:2').length).toBeGreaterThan(0)
    expect(
      screen.getAllByRole('button', { name: /diff.copyValue/ }).length,
    ).toBeGreaterThan(0)
  })
})
