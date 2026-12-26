import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import { RedeployPreviewAction } from './RedeployPreviewAction'

const mutateAsync = vi.fn().mockResolvedValue({})
const list = [
  { pr_number: 1, status: 'failed' },
  { pr_number: 2, status: 'awaiting_approval' },
  { pr_number: 3, status: 'failed' },
]

vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))
vi.mock('@/queries/previewEnvironments', () => ({
  usePreviewEnvironments: () => ({ data: list }),
}))
vi.mock('@/queries/previewRunControls', () => ({
  usePreviewRunAction: () => ({
    mutateAsync,
    isPending: false,
    isSuccess: false,
    error: null,
  }),
}))

describe('RedeployPreviewAction', () => {
  it('redeploys only the failed previews', async () => {
    render(
      <RedeployPreviewAction
        item={{} as AttentionItem}
        feed={{ params: { app: 'web' } } as unknown as AttentionFeedItem}
      />,
    )
    fireEvent.click(screen.getByRole('button'))
    await waitFor(() => expect(mutateAsync).toHaveBeenCalledTimes(2))
    expect(mutateAsync).toHaveBeenLastCalledWith({
      prNumber: 3,
      action: 'redeploy',
    })
  })
})
