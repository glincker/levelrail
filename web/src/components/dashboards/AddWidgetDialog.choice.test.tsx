import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { AddWidgetDialog } from './AddWidgetDialog'

const apps: { name: string }[] = []

vi.mock('../../queries/apps', () => ({
  useAppListOptional: () => ({ data: apps }),
}))
vi.mock('../../queries/nodes', () => ({
  useNodeListOptional: () => ({ data: [] }),
}))
vi.mock('../../queries/databases', () => ({
  useDatabases: () => ({ data: [] }),
}))

async function addedTarget() {
  const onAdd = vi.fn()
  renderWithQueryI18n(
    <AddWidgetDialog open onOpenChange={vi.fn()} existing={[]} onAdd={onAdd} />,
  )
  await userEvent.click(screen.getByRole('button', { name: /add/i }))
  return onAdd
}

describe('AddWidgetDialog target', () => {
  beforeEach(() => {
    apps.length = 0
    window.localStorage.clear()
  })

  it('preselects the only app', async () => {
    apps.push({ name: 'web' })
    expect(await addedTarget()).toHaveBeenCalledWith(
      expect.objectContaining({ target: { kind: 'app', name: 'web' } }),
    )
  })

  it('leaves the choice open when there are two', async () => {
    apps.push({ name: 'web' }, { name: 'api' })
    expect(await addedTarget()).not.toHaveBeenCalled()
  })
})
