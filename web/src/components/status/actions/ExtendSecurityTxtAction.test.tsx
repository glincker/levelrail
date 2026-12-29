import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import { ExtendSecurityTxtAction } from './ExtendSecurityTxtAction'
import { extendSecurityTxt } from './securityTxt'

const mocks = vi.hoisted(() => ({ mutate: vi.fn(), content: '' }))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))
vi.mock('@/queries/domainWellKnown', () => ({
  useDomainWellKnown: () => ({
    data: { files: [{ kind: 'security.txt', content: mocks.content }] },
    error: null,
  }),
  useSaveDomainWellKnown: () => ({
    mutate: mocks.mutate,
    isPending: false,
    error: null,
  }),
}))
vi.mock('@/components/ui/confirm-dialog', () => ({
  ConfirmDialog: (p: { onConfirm: () => void }) => (
    <button type="button" onClick={p.onConfirm}>
      confirm
    </button>
  ),
}))

const view = () =>
  render(
    <ExtendSecurityTxtAction
      item={{} as AttentionItem}
      feed={
        {
          subject: 'a.example.com',
          link: '/domains/a.example.com',
          params: { app: 'web' },
        } as unknown as AttentionFeedItem
      }
    />,
  )

describe('ExtendSecurityTxtAction', () => {
  beforeEach(() => {
    mocks.mutate.mockReset()
  })

  it('changes only the Expires line', () => {
    expect(
      extendSecurityTxt(
        'Contact: mailto:a@example.com\r\nExpires: 2026-01-01T00:00:00Z\r\nPolicy: x\r\n',
        '2028-01-01T00:00:00Z',
      ),
    ).toBe(
      'Contact: mailto:a@example.com\r\nExpires: 2028-01-01T00:00:00Z\r\nPolicy: x\r\n',
    )
  })

  it('saves after confirming', async () => {
    mocks.content = 'Expires: 2026-01-01T00:00:00Z\n'
    view()
    await userEvent.click(screen.getByRole('button'))
    expect(mocks.mutate).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'confirm' }))
    expect(mocks.mutate).toHaveBeenCalled()
  })

  it('leaves a signed file alone', async () => {
    mocks.content = '-----BEGIN PGP SIGNED MESSAGE-----\n'
    view()
    await userEvent.click(screen.getByRole('button'))
    expect(screen.getByRole('link')).toHaveAttribute(
      'href',
      '/domains/a.example.com',
    )
    expect(
      screen.queryByRole('button', { name: 'confirm' }),
    ).not.toBeInTheDocument()
  })
})
