import { fireEvent, render, screen } from '@testing-library/react'
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import i18n from '../../../i18n'
import { ReplicaPicker } from './ReplicaPicker'

let containers: { name: string; node: string }[] = []

vi.mock('../../../queries/appContainers', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../../queries/appContainers')>()),
  useAppContainers: () => ({ data: containers }),
}))

describe('ReplicaPicker', () => {
  beforeAll(async () => {
    await i18n.loadNamespaces('uiShared')
  })

  beforeEach(() => {
    containers = [{ name: 'web-0a1b2c3d', node: 'local' }]
  })

  it('stays hidden with a single replica', () => {
    render(<ReplicaPicker name="web" value={0} onChange={vi.fn()} />)
    expect(screen.queryByRole('combobox')).not.toBeInTheDocument()
  })

  it('lists replicas by number and reports the chosen index', () => {
    containers.push({ name: 'web-0a1b2c3d-r1', node: 'edge' })
    const onChange = vi.fn()
    render(<ReplicaPicker name="web" value={0} onChange={onChange} />)

    expect(
      screen.getByRole('option', { name: 'Replica 2 on edge' }),
    ).toBeInTheDocument()
    fireEvent.change(screen.getByRole('combobox'), { target: { value: '1' } })
    expect(onChange).toHaveBeenCalledWith(1)
  })
})
