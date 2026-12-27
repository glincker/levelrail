import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { InfraCanvasDependents } from './InfraCanvasDependents'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { ProjectTopologyNode } from '../../types/projectTopology'

const db: ProjectTopologyNode = { id: 'db', kind: 'database', label: 'db' }
const api: ProjectTopologyNode = { id: 'api', kind: 'app', label: 'api' }
const nodes = new Map([
  ['db', db],
  ['api', api],
])

describe('InfraCanvasDependents', () => {
  it('lists what needs the selected card and selects it', () => {
    const onSelect = vi.fn()
    renderWithQueryI18n(
      <InfraCanvasDependents
        node={db}
        nodes={nodes}
        edges={[{ from: 'api', to: 'db', kind: 'database_binding' }]}
        onSelect={onSelect}
      />,
    )
    fireEvent.click(screen.getByRole('button', { name: /api/ }))
    expect(onSelect).toHaveBeenCalledWith('api')
    expect(screen.getByText('Only what you can see.')).toBeInTheDocument()
  })

  it('says so when nothing depends on it', () => {
    renderWithQueryI18n(
      <InfraCanvasDependents
        node={db}
        nodes={nodes}
        edges={[]}
        onSelect={vi.fn()}
      />,
    )
    expect(
      screen.getByText('Nothing you can see depends on this.'),
    ).toBeInTheDocument()
  })
})
