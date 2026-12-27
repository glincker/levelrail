import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { Suspense } from 'react'
import { I18nextProvider } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import i18n from '../../i18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { AppDetail } from '../../types/appDetail'
import { ImageDeployPanel } from './ImageDeployPanel'

vi.mock('./PendingChangesCard', () => ({ PendingChangesCard: () => null }))
vi.mock('./ScheduleDeployField', () => ({ ScheduleDeployField: () => null }))
vi.mock('./ProtectedDeployNotice', () => ({
  ProtectedDeployNotice: () => null,
}))
vi.mock('./MigrationBlockedNotice', () => ({
  MigrationBlockedNotice: () => null,
}))

describe('ImageDeployPanel advanced trigger', () => {
  it('is a button that names what opens', async () => {
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={i18n}>
          <Suspense fallback={null}>
            <ImageDeployPanel
              app={{ name: 'web', image: 'nginx:1' } as unknown as AppDetail}
              onClose={vi.fn()}
              onConnectRepo={vi.fn()}
            />
          </Suspense>
        </I18nextProvider>
      </QueryClientProvider>,
    )
    const trigger = await screen.findByRole('button', { name: 'Advanced' })
    expect(trigger).toHaveAttribute('aria-expanded', 'false')
  })
})
