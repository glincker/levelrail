import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { BranchDatabaseDialog } from './databases/BranchDatabaseDialog'
import { BranchEnvOverridesEditor } from './BranchEnvOverridesEditor'
import { DeviceConfigBackups } from './homelab/DeviceConfigBackups'
import { AccessPanel } from './iam/AccessPanel'
import { ImageRetentionCard } from './ImageRetentionCard'
import { PeerBackupCard } from './PeerBackupCard'
import { RegistryCredentialTable } from './RegistryCredentialTable'
import { CompliancePanel } from './security/CompliancePanel'
import { SecretRotationSection } from './env/SecretRotationSection'
import { SharedEnvSecretsCard } from './SharedEnvSecretsCard'
import type { RegistryCredential } from '../types/registryCredential'

vi.mock('./LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button type="button" onClick={onRetry}>
      Retry load
    </button>
  ),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))
vi.mock('../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))
vi.mock('../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

afterEach(() => {
  vi.unstubAllGlobals()
})

const PRINCIPAL = {
  principal_type: 'user',
  principal_id: 'u1',
  name: 'Ada',
  abilities: [],
  policy_ids: ['p1'],
}

// Every request fails with `status` unless `ok` names a body for its path.
function stubFailing(ok: Record<string, unknown> = {}, status = 500) {
  const mock = vi.fn((input: RequestInfo | URL) => {
    const url = input instanceof Request ? input.url : input.toString()
    const hit = Object.keys(ok).find((path) => url.endsWith(path))
    return Promise.resolve(
      new Response(JSON.stringify(hit ? ok[hit] : {}), {
        status: hit ? 200 : status,
      }),
    )
  })
  vi.stubGlobal('fetch', mock)
  return mock
}

const retries = () => screen.findAllByRole('button', { name: 'Retry load' })

describe('a failed load is not reported as empty or off', () => {
  it('shared secrets', async () => {
    const mock = stubFailing()
    renderWithQueryI18n(<SharedEnvSecretsCard scope="project" id="p1" />)
    const retry = await screen.findByRole('button', { name: 'Retry load' })
    const before = mock.mock.calls.length
    await userEvent.click(retry)
    expect(mock.mock.calls.length).toBeGreaterThan(before)
  })

  it('secret rotation', async () => {
    stubFailing({}, 501)
    renderWithQueryI18n(<SecretRotationSection appName="web" />)
    expect(await retries()).toHaveLength(1)
  })

  it('branch env overrides', async () => {
    stubFailing()
    renderWithQueryI18n(<BranchEnvOverridesEditor appName="web" />)
    expect(await retries()).toHaveLength(1)
  })

  it('access reviews and evidence packs', async () => {
    stubFailing()
    renderWithQueryI18n(<CompliancePanel />)
    await waitFor(async () => expect(await retries()).toHaveLength(2))
  })

  it('registry credential usage', async () => {
    stubFailing()
    const credential: RegistryCredential = {
      id: 'c1',
      name: 'ghcr',
      registry_host: 'ghcr.io',
      username: 'bot',
      created_at: '2026-10-01T00:00:00Z',
    }
    renderWithQueryI18n(<RegistryCredentialTable credentials={[credential]} />)
    expect((await retries()).length).toBeGreaterThan(0)
    expect(screen.queryByText('Unused')).not.toBeInTheDocument()
  })

  it('peer backup clients', async () => {
    stubFailing()
    renderWithQueryI18n(<PeerBackupCard />)
    expect(await retries()).toHaveLength(1)
  })

  it('image retention', async () => {
    stubFailing()
    renderWithQueryI18n(<ImageRetentionCard appName="web" />)
    expect(await retries()).toHaveLength(1)
    expect(screen.queryByRole('spinbutton')).not.toBeInTheDocument()
  })

  it('branch dialog backups', async () => {
    stubFailing()
    renderWithQueryI18n(
      <BranchDatabaseDialog
        name="db"
        engine="postgres"
        open
        onOpenChange={vi.fn()}
      />,
    )
    expect(await retries()).toHaveLength(1)
    expect(screen.queryByRole('option')).not.toBeInTheDocument()
  })

  it('attached policies', async () => {
    stubFailing({ '/api/v1/iam/principals': [PRINCIPAL] })
    renderWithQueryI18n(<AccessPanel initialKey="user:u1" />)
    expect((await retries()).length).toBeGreaterThan(0)
  })

  it('device config versions', async () => {
    stubFailing({
      '/api/v1/device-configs': [
        {
          id: 'd1',
          name: 'edge',
          kind: 'opnsense',
          address: '10.0.0.1',
          username: 'op',
          fingerprint: '',
        },
      ],
    })
    renderWithQueryI18n(<DeviceConfigBackups />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Versions' }),
    )
    expect(await retries()).toHaveLength(1)
  })
})
