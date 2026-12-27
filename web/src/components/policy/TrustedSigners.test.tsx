import { screen } from '@testing-library/react'
import { afterEach, describe, it, vi } from 'vitest'
import { TrustedSigners } from './TrustedSigners'
import { expectCallOnlyAfterConfirm, stubApi, writes } from '@/test/confirmGate'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

afterEach(() => vi.unstubAllGlobals())

describe('TrustedSigners', () => {
  it('asks before it removes a signer', async () => {
    const fetchMock = stubApi(() => ({
      signers: [{ label: 'ci', kind: 'key', fingerprint: 'SHA256:abc' }],
    }))
    renderWithQueryI18n(<TrustedSigners disabled={false} />)
    await expectCallOnlyAfterConfirm(
      await screen.findByRole('button', { name: 'Remove signer' }),
      'Remove signer',
      writes(fetchMock),
      'DELETE /api/v1/deploy-policies/signers?label=ci',
    )
  })
})
