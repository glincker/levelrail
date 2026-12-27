import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '../../test/allI18n'
import { UpgradeBackupLink } from './UpgradeBackupLink'

function renderLink(name: string) {
  vi.stubGlobal(
    'fetch',
    vi
      .fn()
      .mockResolvedValue(
        new Response(JSON.stringify([{ name: 'cp-1.db.gz' }]), { status: 200 }),
      ),
  )
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <UpgradeBackupLink name={name} />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('UpgradeBackupLink', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('links to a kept backup', async () => {
    renderLink('cp-1.db.gz')
    expect(
      await screen.findByRole('link', { name: 'Download pre-upgrade backup' }),
    ).toHaveAttribute('href', '/api/v1/system/backups/cp-1.db.gz/download')
  })

  it('says when the backup was pruned', async () => {
    renderLink('cp-0.db.gz')
    expect(await screen.findByText(/no longer kept/)).toBeInTheDocument()
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })
})
