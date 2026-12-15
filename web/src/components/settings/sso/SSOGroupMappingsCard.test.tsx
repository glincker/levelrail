import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { RoleResource } from '@/queries/roles'
import { SSOGroupMappingsCard } from './SSOGroupMappingsCard'

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const teams = [
  {
    id: 't1',
    name: 'Platform',
    default: false,
    role: 'owner',
    member_count: 1,
    created_at: '',
  },
  {
    id: 't2',
    name: 'Support',
    default: false,
    role: 'owner',
    member_count: 1,
    created_at: '',
  },
]
const roles = [{ id: 'r1', name: 'Admin' }] as RoleResource[]

describe('SSOGroupMappingsCard team column', () => {
  it('maps one group to several teams and sends team_ids on save', async () => {
    const puts: Record<string, unknown>[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          puts.push(JSON.parse(init.body as string) as Record<string, unknown>)
          return Promise.resolve(json({ mappings: [] }))
        }
        return Promise.resolve(json(teams))
      }),
    )
    renderWithQueryI18n(
      <SSOGroupMappingsCard
        mappings={[
          { group: 'eng', role_id: 'r1', priority: 0, team_ids: ['t1'] },
        ]}
        roles={roles}
      />,
    )
    expect(await screen.findByText('Platform')).toBeTruthy()
    const add = await screen.findByLabelText('Add team')
    fireEvent.change(add, { target: { value: 't2' } })
    expect(await screen.findByText('Support')).toBeTruthy()
    fireEvent.click(screen.getByText('Save mappings'))
    await waitFor(() => expect(puts).toHaveLength(1))
    expect(puts[0]).toEqual({
      mappings: [
        { group: 'eng', role_id: 'r1', priority: 0, team_ids: ['t1', 't2'] },
      ],
    })
  })

  it('omits team_ids for untouched rows so stored teams stay', async () => {
    const puts: Record<string, unknown>[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          puts.push(JSON.parse(init.body as string) as Record<string, unknown>)
          return Promise.resolve(json({ mappings: [] }))
        }
        return Promise.resolve(json(teams))
      }),
    )
    renderWithQueryI18n(
      <SSOGroupMappingsCard
        mappings={[{ group: 'ops', role_id: 'r1', priority: 1 }]}
        roles={roles}
      />,
    )
    fireEvent.click(screen.getByText('Save mappings'))
    await waitFor(() => expect(puts).toHaveLength(1))
    expect(puts[0]).toEqual({
      mappings: [{ group: 'ops', role_id: 'r1', priority: 1 }],
    })
  })

  it('keeps the teams of a renamed group in the save body', async () => {
    const puts: Record<string, unknown>[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          puts.push(JSON.parse(init.body as string) as Record<string, unknown>)
          return Promise.resolve(json({ mappings: [] }))
        }
        return Promise.resolve(json(teams))
      }),
    )
    renderWithQueryI18n(
      <SSOGroupMappingsCard
        mappings={[
          { group: 'eng', role_id: 'r1', priority: 0, team_ids: ['t1'] },
          { group: 'ops', role_id: 'r1', priority: 1 },
        ]}
        roles={roles}
      />,
    )
    const [first] = await screen.findAllByLabelText('Group name')
    fireEvent.change(first as HTMLElement, { target: { value: 'platform' } })
    fireEvent.click(screen.getByText('Save mappings'))
    await waitFor(() => expect(puts).toHaveLength(1))
    expect(puts[0]).toEqual({
      mappings: [
        { group: 'platform', role_id: 'r1', priority: 0, team_ids: ['t1'] },
        { group: 'ops', role_id: 'r1', priority: 1 },
      ],
    })
  })
})
