import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

vi.mock('../../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (k: string) => k,
}))

import { NodeInspectorStrip } from './NodeInspector'
import {
  INSPECTOR_TABS,
  inspectorTabFromContext,
  isInspectorTab,
} from './inspectorTabs'
import { parityById } from '../../../lib/parity/registry'

describe('NodeInspectorStrip', () => {
  it('reports the chosen registry slug', async () => {
    const onTabChange = vi.fn()
    render(<NodeInspectorStrip tab={null} onTabChange={onTabChange} />)
    await userEvent.click(screen.getByRole('tab', { name: 'tab.logs' }))
    expect(onTabChange).toHaveBeenCalledWith('logs')
  })
  it('maps summary back to no tab', async () => {
    const onTabChange = vi.fn()
    render(<NodeInspectorStrip tab="logs" onTabChange={onTabChange} />)
    await userEvent.click(screen.getByRole('tab', { name: 'summary' }))
    expect(onTabChange).toHaveBeenCalledWith(null)
  })
  it('lines every tab up with an inspector-tab registry row', () => {
    for (const id of INSPECTOR_TABS) {
      expect(parityById(`app.${id}`)?.canvas).toEqual({
        kind: 'inspector-tab',
        tab: id,
      })
    }
    expect(isInspectorTab('nope')).toBe(false)
  })
  it('opens the tab named by the view context', () => {
    expect(inspectorTabFromContext({ node: 'app:web', tab: 'deploys' })).toBe(
      'deploys',
    )
    expect(
      inspectorTabFromContext({ node: 'app:web', tab: 'source' }),
    ).toBeNull()
  })
})
