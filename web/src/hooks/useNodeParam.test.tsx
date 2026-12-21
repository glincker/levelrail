import { render, renderHook, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { NodeTargetChip } from '../components/NodeTargetChip'
import { useNodeParam } from './useNodeParam'
import type { NodeResource } from '../types/nodeDetail'

const list = vi.hoisted(() => {
  const state: { data: unknown; isPending: boolean } = {
    data: undefined,
    isPending: true,
  }
  return { state }
})
vi.mock('../queries/nodes', () => ({
  useNodeListOptional: () => list.state,
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (k: string, o?: { name?: string }) => `${k}:${o?.name ?? ''}`,
  }),
}))

function node(id: string, over: Partial<NodeResource> = {}): NodeResource {
  return {
    id,
    name: `name-${id}`,
    accepts_app_workloads: true,
    schedulable: true,
    ...over,
  } as unknown as NodeResource
}

beforeEach(() => {
  list.state = {
    data: [node('n1'), node('n2', { schedulable: false })],
    isPending: false,
  }
})

describe('useNodeParam', () => {
  it('resolves a valid node', () => {
    const { result } = renderHook(() => useNodeParam('n1'))
    expect(result.current.status).toBe('ready')
  })
  it('degrades unknown and unschedulable ids to invalid', () => {
    expect(renderHook(() => useNodeParam('nope')).result.current.status).toBe(
      'invalid',
    )
    expect(renderHook(() => useNodeParam('n2')).result.current.status).toBe(
      'invalid',
    )
  })
  it('is none without a param and loading while the list loads', () => {
    expect(
      renderHook(() => useNodeParam(undefined)).result.current.status,
    ).toBe('none')
    list.state = { data: undefined, isPending: true }
    expect(renderHook(() => useNodeParam('n1')).result.current.status).toBe(
      'loading',
    )
  })
})

describe('NodeTargetChip', () => {
  it('shows the chip for a ready node and nothing for invalid', () => {
    render(<NodeTargetChip target={{ status: 'ready', node: node('n1') }} />)
    expect(screen.getByText('done.deployingTo:name-n1')).toBeTruthy()
    const { container } = render(
      <NodeTargetChip target={{ status: 'invalid' }} />,
    )
    expect(container.textContent).toBe('')
  })
})
