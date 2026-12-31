import { describe, expect, it } from 'vitest'
import type { AppDetail } from '../types/appDetail'
import type { Diagnosis, DiagnosisChange } from '../types/diagnosis'
import {
  envBinding,
  formatChangeValue,
  patchApp,
  readyEnvChanges,
  stillOffered,
  StaleFixError,
} from './diagnosisFix'

const app = {
  name: 'web',
  image: 'web:1',
  port: 3000,
  bind_address: 'private',
  strategy: 'recreate',
  replicas: 1,
  env: { A: '1' },
  resources: { memory_bytes: 268435456 },
  health: { readiness: { path: '/health' } },
} as unknown as AppDetail

describe('patchApp', () => {
  it('changes the port without mutating the input', () => {
    const next = patchApp(
      app,
      [{ field: 'port', from: '3000', to: '8080' }],
      {},
    )
    expect(next.port).toBe(8080)
    expect(app.port).toBe(3000)
  })

  it('raises the memory limit', () => {
    const next = patchApp(
      app,
      [
        {
          field: 'resources.memory_bytes',
          from: '268435456',
          to: '536870912',
        },
      ],
      {},
    )
    expect(next.resources?.memory_bytes).toBe(536870912)
    expect(next.resources?.swap_memory_bytes).toBeUndefined()
  })

  it('moves a stored swap limit with the memory limit', () => {
    const mib = 1048576
    const next = patchApp(
      {
        ...app,
        resources: {
          memory_bytes: 256 * mib,
          swap_memory_bytes: 512 * mib,
        },
      },
      [
        {
          field: 'resources.memory_bytes',
          from: String(256 * mib),
          to: String(768 * mib),
        },
      ],
      {},
    )
    expect(next.resources?.swap_memory_bytes).toBe(1024 * mib)
  })

  it('changes the readiness path and sets env from input', () => {
    const next = patchApp(
      app,
      [
        { field: 'health.readiness.path', from: '/health', to: '/healthz' },
        { field: 'env.API_KEY', from: '', to: '', needs_input: true },
      ],
      { 'env.API_KEY': 'secret' },
    )
    expect(next.health?.readiness?.path).toBe('/healthz')
    expect(next.env).toEqual({ A: '1', API_KEY: 'secret' })
  })

  it('refuses stale changes', () => {
    expect(() =>
      patchApp(app, [{ field: 'port', from: '9999', to: '8080' }], {}),
    ).toThrow(StaleFixError)
    expect(() =>
      patchApp(
        app,
        [{ field: 'health.readiness.path', from: '/x', to: '/y' }],
        {},
      ),
    ).toThrow(StaleFixError)
    expect(() =>
      patchApp(app, [{ field: 'env.A', from: '', to: '', needs_input: true }], {
        'env.A': 'new',
      }),
    ).toThrow(StaleFixError)
  })

  it('requires a value for input changes and rejects unknown fields', () => {
    expect(() =>
      patchApp(
        app,
        [{ field: 'env.B', from: '', to: '', needs_input: true }],
        {},
      ),
    ).toThrow(/required/)
    expect(() =>
      patchApp(app, [{ field: 'image', from: '', to: 'x' }], {}),
    ).toThrow(/Unsupported/)
  })
})

describe('formatChangeValue', () => {
  it('shows memory in MiB', () => {
    expect(formatChangeValue('resources.memory_bytes', '536870912')).toBe(
      '512 MiB',
    )
    expect(formatChangeValue('port', '')).toBe('unset')
  })
})

describe('start command fix', () => {
  const change = { field: 'command', from: '', to: '', needs_input: true }

  it('sets it in shell form and refuses to overwrite one', () => {
    const next = patchApp(app, [change], { command: 'npm run start' })
    expect(next.command).toEqual(['sh', '-c', 'npm run start'])
    expect(() => patchApp(next, [change], { command: 'x' })).toThrow(
      StaleFixError,
    )
  })
})

describe('envBinding', () => {
  it('shows where a value points without its credentials', () => {
    const withUrl = {
      ...app,
      env: { DATABASE_URL: 'postgres://u:pw@localhost:5432/tok3n?x=1' },
    }
    expect(envBinding(withUrl, 'DATABASE_URL')).toMatchObject({
      kind: 'value',
      value: 'postgres://localhost:5432',
    })
    expect(envBinding(app, 'DATABASE_URL')).toEqual({ kind: 'none' })
  })

  it('reports a value the server masked as hidden, not as a value', () => {
    const masked = {
      ...app,
      env: { DATABASE_URL: '••••••••' },
      env_meta: {
        DATABASE_URL: { sensitive: true, set: true, value_redacted: true },
      },
    }
    expect(envBinding(masked, 'DATABASE_URL')).toEqual({ kind: 'hidden' })
  })
})

describe('patchApp pre-deploy command', () => {
  const change = { field: 'hooks.pre_deploy', from: '', to: 'x' }

  it('sets the command', () => {
    const next = patchApp(app, [{ ...change, needs_input: true }], {
      'hooks.pre_deploy': 'npx prisma migrate deploy',
    })
    expect(next.hooks?.pre_deploy).toBe('npx prisma migrate deploy')
  })

  it('refuses to replace a command already set', () => {
    const hooked = { ...app, hooks: { pre_deploy: 'make db' } }
    expect(() => patchApp(hooked, [change], {})).toThrow(StaleFixError)
  })
})

describe('env fixes', () => {
  const change = { field: 'env.ORIGIN', from: '', to: 'https://a.example.com' }

  it.each([
    { vault_env: { ORIGIN: { path: 'kv/web', key: 'origin' } } },
    { database_env: { ORIGIN: { database: 'main', field: 'url' } } },
    {
      database_attachment: {
        database_name: 'main',
        env_var: 'ORIGIN',
        field: 'url',
      },
    },
  ])('refuses a key that now comes from elsewhere', (extra) => {
    const linked = { ...app, ...extra } as unknown as AppDetail
    expect(() => patchApp(linked, [change], {})).toThrow(StaleFixError)
  })

  it('needs a new diagnosis only for values it filled in', () => {
    const typed = { ...change, needs_input: true }
    const port = { field: 'port', from: '1', to: '2' }
    expect(readyEnvChanges([change, typed, port])).toEqual([change])
  })

  it('is no longer offered once the value has to be typed', () => {
    const diagnosis = (c: DiagnosisChange) =>
      ({ causes: [{ fixes: [{ changes: [c] }] }] }) as unknown as Diagnosis
    expect(stillOffered(diagnosis(change), change)).toBe(true)
    expect(
      stillOffered(diagnosis({ ...change, needs_input: true }), change),
    ).toBe(false)
    expect(stillOffered({} as Diagnosis, change)).toBe(false)
  })
})
