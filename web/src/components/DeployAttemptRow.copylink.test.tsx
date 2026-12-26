import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import commonEn from '../locales/en/common.json'
import deployDetailEn from '../locales/en/deployDetail.json'
import uiSharedEn from '../locales/en/uiShared.json'
import { DeployAttemptRow } from './DeployAttemptRow'

const copy = vi.hoisted(() => vi.fn(() => Promise.resolve(true)))
vi.mock('../lib/clipboard', () => ({ copyText: copy }))
vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return { ...actual, useNavigate: () => vi.fn(), Link: () => null }
})
vi.mock('../queries/deploys', () => ({
  isPendingApproval: () => false,
  useTriggerDeploy: () => ({ isPending: false, mutate: vi.fn() }),
}))
vi.mock('../queries/deployControl', () => ({
  useRollbackToDeploy: () => ({ isPending: false, mutate: vi.fn() }),
}))
vi.mock('../hooks/useRollbackOffer', () => ({ useRollbackOffer: () => null }))
vi.mock('./DeployPinButton', () => ({
  DeployPinButton: () => null,
  DeployPinnedBadge: () => null,
}))
vi.mock('../queries/publishLock', () => ({
  usePublishLockActions: () => ({
    publish: { mutate: vi.fn() },
    rollbackAndLock: { isPending: false, mutate: vi.fn() },
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common', 'deployDetail', 'uiShared'],
  defaultNS: 'common',
  resources: {
    en: {
      common: commonEn,
      deployDetail: deployDetailEn,
      uiShared: uiSharedEn,
    },
  },
  interpolation: { escapeValue: false },
})

describe('DeployAttemptRow copy link', () => {
  it('copies an absolute link to the deploy from the row menu', async () => {
    const user = userEvent.setup()
    render(
      <I18nextProvider i18n={i18n}>
        <DeployAttemptRow
          appName="web"
          attempt={{
            id: 'dep_1',
            service_name: 'web',
            image: 'web:1',
            status: 'failed',
            started_at: '2026-09-24T10:00:00Z',
          }}
          isLatestAttempt={false}
          conditions={[]}
          isSelected={false}
          onToggleSelected={vi.fn()}
          protectedEnv={undefined}
          ackProtected={false}
        />
      </I18nextProvider>,
    )
    await user.click(screen.getByRole('button', { name: /actions/i }))
    await user.click(await screen.findByRole('menuitem', { name: 'Copy link' }))
    expect(copy).toHaveBeenCalledWith(
      `${window.location.origin}/apps/web/deploys/dep_1/logs`,
      undefined,
      { title: 'Link copied' },
    )
  })
})
