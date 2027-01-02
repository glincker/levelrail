import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import nodeRetireEn from '../locales/en/nodeRetire.json'
import nodesEn from '../locales/en/nodes.json'
import { ApiError } from '../lib/apiError'
import { DeleteNodeDialog } from './DeleteNodeDialog'

void i18next.use(initReactI18next).init({
  lng: 'en',
  ns: ['nodes'],
  defaultNS: 'nodes',
  resources: { en: { nodes: nodesEn, nodeRetire: nodeRetireEn } },
  interpolation: { escapeValue: false },
})

const resources = vi.hoisted(() => ({ current: {} }))
vi.mock('../queries/nodeResources', () => ({
  useNodeResources: () => resources.current,
}))
const mutation = vi.hoisted(() => {
  const current: { error?: Error } = {}
  return { current, mutate: vi.fn() }
})
vi.mock('../queries/nodes', () => ({
  useDeleteNode: () => ({
    isPending: false,
    isError: !!mutation.current.error,
    error: mutation.current.error,
    mutate: mutation.mutate,
    reset: vi.fn(),
  }),
  useNode: () => ({ data: undefined }),
}))

const provisions = vi.hoisted(() => ({ current: [] as object[] }))
vi.mock('../queries/nodeProvision', () => ({
  useNodeProvisions: () => ({ data: provisions.current }),
  useDestroyNodeProvision: () => ({}),
}))

function openDialog(state: object) {
  resources.current = state
  render(<DeleteNodeDialog id="n1" name="w1" />)
  fireEvent.click(screen.getByRole('button', { name: nodesEn.delete.trigger }))
  fireEvent.change(screen.getByRole('textbox'), { target: { value: 'w1' } })
}

const confirm = () =>
  screen.getByRole('button', { name: nodesEn.delete.confirm })

describe('DeleteNodeDialog', () => {
  it('waits for the app list before it can confirm', () => {
    openDialog({ isLoading: true })
    expect(confirm()).toBeDisabled()
  })

  it('says when the app list could not be read', () => {
    openDialog({ isError: true, error: new Error('boom') })
    expect(screen.getByRole('alert')).toHaveTextContent('boom')
  })

  it('says a cloud machine keeps billing', () => {
    provisions.current = [
      { node_id: 'n1', status: 'ready', provider: 'hetzner' },
    ]
    openDialog({})
    expect(screen.getByRole('alert')).toHaveTextContent('hetzner')
    provisions.current = []
  })

  it('offers force only for pending spread cleanup', () => {
    mutation.current = {
      error: new ApiError(
        409,
        'node "w1" still has spread cleanup pending; let the rollout finish, or retry with ?force=true to drop the cleanup rows',
      ),
    }
    openDialog({})
    fireEvent.click(
      screen.getByRole('button', { name: nodesEn.delete.forceConfirm }),
    )
    expect(mutation.mutate).toHaveBeenCalledWith(
      { id: 'n1', force: true },
      expect.anything(),
    )
    mutation.current = {}
  })

  it('offers no force for another conflict', () => {
    mutation.current = { error: new ApiError(409, 'node "w1" is busy') }
    openDialog({})
    expect(
      screen.queryByRole('button', { name: nodesEn.delete.forceConfirm }),
    ).not.toBeInTheDocument()
    mutation.current = {}
  })
})
