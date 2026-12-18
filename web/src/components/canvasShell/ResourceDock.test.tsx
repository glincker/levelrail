import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

vi.mock('../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (k: string, o?: { name?: string }) =>
    o?.name ? `${k}:${o.name}` : k,
}))

import { ResourceDock } from './ResourceDock'

function dock(onCloseEntry = vi.fn(), onPick = vi.fn(), onClose = vi.fn()) {
  render(
    <ResourceDock
      title="web"
      entries={[
        { key: 'app:web', label: 'web' },
        { key: 'app:api', label: 'api' },
      ]}
      activeKey="app:web"
      onPick={onPick}
      pinned
      canPin
      onTogglePin={vi.fn()}
      onClose={onClose}
      onCloseEntry={onCloseEntry}
    >
      body
    </ResourceDock>,
  )
  return { onCloseEntry, onPick }
}

describe('ResourceDock pinned strip', () => {
  it('lists pinned tabs with titles and close buttons', () => {
    const { onCloseEntry, onPick } = dock()
    expect(screen.getByRole('button', { name: 'api' })).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'api' }))
    expect(onPick).toHaveBeenCalledWith('app:api')
    fireEvent.click(screen.getByRole('button', { name: 'sheet.closeTab:api' }))
    expect(onCloseEntry).toHaveBeenCalledWith('app:api')
  })
})

describe('ResourceDock Escape', () => {
  it('closes from the map, from the sheet, and not from a text field', () => {
    const onClose = vi.fn()
    dock(vi.fn(), vi.fn(), onClose)
    const map = document.createElement('div')
    map.tabIndex = 0
    document.body.appendChild(map)
    map.focus()
    fireEvent.keyDown(map, { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(1)
    fireEvent.keyDown(screen.getByRole('button', { name: 'api' }), {
      key: 'Escape',
    })
    expect(onClose).toHaveBeenCalledTimes(2)
    const input = document.createElement('input')
    document.body.appendChild(input)
    fireEvent.keyDown(input, { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(2)
  })
})

describe('ResourceDock focus restore', () => {
  it('returns focus to the opener on close and skips a removed opener', () => {
    const opener = document.createElement('button')
    document.body.appendChild(opener)
    opener.focus()
    const first = render(
      <ResourceDock
        title="web"
        entries={[]}
        activeKey=""
        onPick={vi.fn()}
        pinned={false}
        canPin={false}
        onTogglePin={vi.fn()}
        onClose={vi.fn()}
      >
        body
      </ResourceDock>,
    )
    expect(document.activeElement).not.toBe(opener)
    first.unmount()
    expect(document.activeElement).toBe(opener)
    opener.focus()
    const second = render(
      <ResourceDock
        title="web"
        entries={[]}
        activeKey=""
        onPick={vi.fn()}
        pinned={false}
        canPin={false}
        onTogglePin={vi.fn()}
        onClose={vi.fn()}
      >
        body
      </ResourceDock>,
    )
    opener.remove()
    second.unmount()
    expect(document.activeElement).toBe(document.body)
  })
})
