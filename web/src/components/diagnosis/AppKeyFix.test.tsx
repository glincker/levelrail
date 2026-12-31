import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18n from '../../i18n'
import { ApiError, readErrorMessage } from '../../lib/apiError'
import type { DiagnosisFix } from '../../types/diagnosis'
import { AppKeyFix } from './AppKeyFix'

await i18n.loadNamespaces(['fixit'])

const setSecret = vi.fn()
const fetchSecretKeys = vi.fn()
let allowed = true
let app: Record<string, unknown> = {}

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => allowed }),
}))
vi.mock('../../queries/apps', () => ({
  fetchApp: () => Promise.resolve(app),
}))
vi.mock('../../queries/secrets', () => ({
  secretKeys: { list: (name: string) => ['secrets', name] },
  fetchSecretKeys: (...args: unknown[]) => fetchSecretKeys(...args) as unknown,
  setSecret: (...args: unknown[]) => setSecret(...args) as unknown,
}))

const fixes: DiagnosisFix[] = [
  {
    n: 1,
    label: 'Generate APP_KEY',
    kind: 'manual',
    changes: [{ field: 'env.APP_KEY', from: '', to: '', needs_input: true }],
  },
]

function renderFix() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AppKeyFix appName="web" fixes={fixes} />
    </QueryClientProvider>,
  )
}

async function generate() {
  await userEvent.click(
    screen.getByRole('button', { name: /Generate APP_KEY/ }),
  )
  await waitFor(() => expect(screen.getByRole('status')).toBeTruthy())
}

describe('AppKeyFix', () => {
  beforeEach(() => {
    allowed = true
    app = { image: 'web:1', env: {} }
    setSecret.mockReset().mockResolvedValue({})
    fetchSecretKeys.mockReset().mockResolvedValue([])
  })

  it('saves a generated key without showing it', async () => {
    renderFix()
    await generate()
    const input = setSecret.mock.calls[0]?.[1] as {
      value: string
      onlyIfAbsent?: boolean
    }
    expect(input.onlyIfAbsent).toBe(true)
    expect(input.value).toMatch(/^base64:/)
    expect(document.body.textContent).not.toContain(input.value)
  })

  it('does not replace an existing key', async () => {
    fetchSecretKeys.mockResolvedValue([{ key: 'APP_KEY' }])
    renderFix()
    await generate()
    expect(setSecret).not.toHaveBeenCalled()
  })

  it.each([
    ['a vault reference', { vault_env: { APP_KEY: { path: 'a', key: 'b' } } }],
    ['a database link', { database_env: { APP_KEY: { database: 'main' } } }],
    ['an attachment', { database_attachment: { env_var: 'APP_KEY' } }],
  ])('does not shadow %s', async (_label, extra) => {
    app = { ...app, ...extra }
    renderFix()
    await generate()
    expect(setSecret).not.toHaveBeenCalled()
    expect(screen.getByRole('status').textContent).toMatch(/already set/)
  })

  it('reports a key another tab saved first as already set', async () => {
    const message = await readErrorMessage(
      new Response(
        JSON.stringify({ error: 'key taken', code: 'secret_exists' }),
        { status: 409, headers: { 'Content-Type': 'application/json' } },
      ),
      'failed',
    )
    setSecret.mockRejectedValue(new ApiError(409, message))
    renderFix()
    await generate()
    expect(setSecret).toHaveBeenCalledTimes(1)
    expect(screen.getByRole('status').textContent).toMatch(/already set/)
  })

  it('is hidden without the right to write secrets', () => {
    allowed = false
    renderFix()
    expect(screen.queryByRole('button')).toBeNull()
  })
})
