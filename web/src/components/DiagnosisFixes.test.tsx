import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18n from '../i18n'
import type { Diagnosis } from '../types/diagnosis'
import { DiagnosisFixes } from './DiagnosisFixes'

await i18n.loadNamespaces(['fixit', 'connectSetup'])

const mutate = vi.fn()
const diagnosis: Diagnosis = {
  explanation: 'x',
  suggestion: 'y',
  confidence: 'high',
  matched_signals: [],
  recent_changes: {
    changes: [
      {
        at: '2026-01-01T00:00:00Z',
        kind: 'env',
        actor: 'sam',
        title: 'Environment changed',
        likely_cause: true,
      },
    ],
  },
  causes: [
    {
      code: 'WRONG_PORT',
      title: 'App listens on a different port than configured',
      explanation: 'Configured for 3000 but listens on 8080.',
      confidence: 'high',
      evidence: [{ source: 'logs', excerpt: 'listening on 8080' }],
      fixes: [
        {
          n: 1,
          label: 'Change the app port from 3000 to 8080',
          kind: 'patch',
          redeploy: true,
          changes: [{ field: 'port', from: '3000', to: '8080' }],
        },
        {
          n: 2,
          label: 'Set API_KEY',
          kind: 'input',
          changes: [
            { field: 'env.API_KEY', from: '', to: '', needs_input: true },
          ],
        },
        {
          n: 3,
          label: 'Fix volume owner',
          kind: 'manual',
          changes: [],
          hint: 'chown the host directory',
        },
      ],
    },
    {
      code: 'DEPENDENCY_UNREACHABLE',
      title: 'App cannot reach its database',
      explanation: 'Could not reach localhost:5432.',
      confidence: 'high',
      evidence: [],
      fixes: [
        {
          n: 4,
          label: 'Connect a database as DATABASE_URL',
          kind: 'manual',
          changes: [{ field: 'connection.DATABASE_URL', from: '', to: '' }],
        },
      ],
    },
    {
      code: 'NETWORK_REFUSED',
      title: 'A declared network was refused',
      explanation: 'The node refused a network.',
      confidence: 'high',
      evidence: [],
      fixes: [],
    },
    {
      code: 'BUILD_OUT_OF_DISK',
      title: 'No space left on device',
      explanation: 'The disk is full.',
      confidence: 'high',
      evidence: [],
      fixes: [],
    },
  ],
}

const connect = vi.fn()

vi.mock('@tanstack/react-query', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-query')>()),
  useQuery: () => ({
    data: { env: { DATABASE_URL: 'postgres://u:pw@localhost:5432/app' } },
  }),
}))
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  Link: ({ to }: { to: string }) => <a href={to}>cleanup</a>,
}))
vi.mock('../queries/apps', () => ({ appDetailQueryOptions: () => ({}) }))
vi.mock('../queries/appConnections', () => ({
  useConnectableDatabases: () => ({
    data: [{ name: 'main', engine: 'postgres' }],
  }),
}))

vi.mock('../queries/diagnosis', () => ({
  useDiagnosis: () => ({ data: diagnosis }),
  useApplyDiagnosisFix: () => ({ isPending: false, mutate }),
  useConnectDatabaseFix: () => ({ isPending: false, mutate: connect }),
}))

function previewButton(index: number): HTMLElement {
  const button = screen.getAllByRole('button', { name: /Preview fix/ })[index]
  if (!button) {
    throw new Error(`no preview button at ${index}`)
  }
  return button
}

describe('DiagnosisFixes', () => {
  it('links a refused network to the compose file editor', () => {
    const { container } = render(<DiagnosisFixes appName="web" />)
    expect(
      container.querySelector('a[href="/apps/$name/services"]'),
    ).toBeTruthy()
  })

  it('lists recent changes and marks the flagged one', () => {
    render(<DiagnosisFixes appName="web" />)
    expect(screen.getByText('Environment changed')).toBeTruthy()
    expect(screen.getByText('Likely cause')).toBeTruthy()
  })

  it('previews a patch fix and applies it', () => {
    render(<DiagnosisFixes appName="web" deployId="d1" />)
    expect(screen.getByText('[logs] listening on 8080')).toBeTruthy()
    expect(screen.getByText('chown the host directory')).toBeTruthy()

    fireEvent.click(previewButton(0))
    expect(screen.getByText('3000 -> 8080')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Apply fix' }))
    expect(mutate).toHaveBeenCalledTimes(1)
    expect(mutate.mock.calls.at(0)?.at(0)).toMatchObject({ redeploy: true })
  })

  it('blocks an input fix until a value is entered', () => {
    render(<DiagnosisFixes appName="web" />)
    fireEvent.click(previewButton(1))
    const apply = screen.getByRole('button', { name: 'Apply fix' })
    expect((apply as HTMLButtonElement).disabled).toBe(true)
    fireEvent.change(screen.getByLabelText('Value for env.API_KEY'), {
      target: { value: 'k' },
    })
    expect((apply as HTMLButtonElement).disabled).toBe(false)
  })

  it('connects only a picked database and shows what it replaces', () => {
    render(<DiagnosisFixes appName="web" />)
    fireEvent.click(screen.getByRole('button', { name: 'Connect a database' }))
    const confirm = screen.getByRole('button', { name: 'Connect' })
    expect((confirm as HTMLButtonElement).disabled).toBe(true)
    expect(
      screen.getByText(/now set to postgres:\/\/localhost:5432\./),
    ).toBeTruthy()
    fireEvent.change(screen.getByRole('combobox', { name: 'Database' }), {
      target: { value: 'main' },
    })
    fireEvent.click(confirm)
    expect(connect.mock.calls.at(0)?.at(0)).toMatchObject({
      database: 'main',
      envVar: 'DATABASE_URL',
    })
    expect(
      screen.getAllByRole('link').map((l) => l.getAttribute('href')),
    ).toContain('/settings/cleanup')
  })
})
