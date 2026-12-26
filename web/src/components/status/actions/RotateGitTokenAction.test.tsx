import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import { RotateGitTokenAction } from './RotateGitTokenAction'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))
vi.mock('@/queries/gitConnections', () => ({
  gitConnectionsQueryOptions: () => ({}),
}))
vi.mock('@tanstack/react-query', () => ({
  useQuery: () => ({ data: [{ id: 'c1', label: 'lab' }] }),
}))
vi.mock('@/components/settings/git/RotateGitTokenDialog', () => ({
  RotateGitTokenDialog: () => null,
}))

const view = (canRotate: string) =>
  render(
    <RotateGitTokenAction
      item={{} as AttentionItem}
      feed={
        {
          params: { connection_id: 'c1', can_rotate: canRotate },
        } as unknown as AttentionFeedItem
      }
    />,
  )

describe('RotateGitTokenAction', () => {
  it('offers rotate when the host can self rotate', () => {
    view('true')
    expect(screen.getByRole('button')).toHaveTextContent('rotate.confirm')
  })

  it('leaves the link for other hosts', () => {
    view('false')
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
