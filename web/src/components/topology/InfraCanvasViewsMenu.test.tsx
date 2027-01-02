import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { defaultLayerState } from '../../lib/canvasLayers'
import { InfraCanvasViewsMenu } from './InfraCanvasViewsMenu'
import { Toaster } from '@/components/ui/toast'

const canDeploy = vi.hoisted(() => ({ value: true }))
vi.mock('../../hooks/useCanDeploy', () => ({
  useCanDeploy: () => canDeploy.value,
}))

const onCall = {
  id: 'v_abcdefghij',
  name: 'On call',
  camera: { x: 40, y: -20, zoom: 1.5 },
  layers: ['data', 'jobs'],
  show_empty: false,
  map_mode: 'locked',
  usage_mode: 'cpu',
  updated_at: '2026-12-18T00:00:00Z',
}

function mount(readOnly: boolean, onApply = vi.fn()) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ views: [onCall], hash: 'h1' }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    ),
  )
  renderWithQueryI18n(
    <>
      <InfraCanvasViewsMenu
        projectId="p1"
        readOnly={readOnly}
        layers={defaultLayerState()}
        mapMode="edit"
        usageMode="off"
        getCamera={() => ({ x: 0, y: 0, scale: 1 })}
        onApply={onApply}
      />
      <Toaster />
    </>,
  )
  return onApply
}

afterEach(() => {
  vi.unstubAllGlobals()
  canDeploy.value = true
})

describe('InfraCanvasViewsMenu', () => {
  it('switches views from the list and with Alt+1', async () => {
    const user = userEvent.setup()
    const onApply = mount(false)
    await user.click(screen.getByRole('button', { name: 'Views' }))
    await user.click(
      await screen.findByRole('button', { name: 'Switch to view On call' }),
    )
    expect(onApply).toHaveBeenCalledWith(onCall)
    await user.keyboard('{Alt>}{1}{/Alt}')
    expect(onApply).toHaveBeenCalledTimes(2)
  })

  it('sends no delete when a view deletion is undone', async () => {
    const user = userEvent.setup()
    mount(false)
    await user.click(screen.getByRole('button', { name: 'Views' }))
    await user.click(
      await screen.findByRole('button', { name: 'Delete view On call' }),
    )
    await user.click(await screen.findByRole('button', { name: 'Undo' }))
    const calls = vi.mocked(fetch).mock.calls
    expect(calls.some(([, init]) => init?.method === 'DELETE')).toBe(false)
  })

  it('hides save controls when the user cannot write the project', async () => {
    const user = userEvent.setup()
    canDeploy.value = false
    mount(false)
    await user.click(screen.getByRole('button', { name: 'Views' }))
    await screen.findByRole('button', { name: 'Switch to view On call' })
    expect(screen.queryByRole('button', { name: 'Save view' })).toBeNull()
    expect(screen.queryByRole('button', { name: /^Delete view/ })).toBeNull()
  })

  it('hides save, rename and delete for read-only users', async () => {
    const user = userEvent.setup()
    mount(true)
    await user.click(screen.getByRole('button', { name: 'Views' }))
    await screen.findByRole('button', { name: 'Switch to view On call' })
    expect(screen.queryByRole('button', { name: 'Save view' })).toBeNull()
    expect(screen.queryByRole('button', { name: /^Rename view/ })).toBeNull()
    expect(screen.queryByRole('button', { name: /^Delete view/ })).toBeNull()
  })
})
