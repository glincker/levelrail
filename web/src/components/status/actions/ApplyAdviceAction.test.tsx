import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import { ApplyAdviceAction } from './ApplyAdviceAction'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@/queries/resourceAdvisor', () => ({
  useAdvisorFindings: () => ({
    data: { findings: [{ id: 'app/web/mem', can_apply: true }] },
  }),
}))
vi.mock('@/components/resourceAdvisor/ApplyFindingDialog', () => ({
  ApplyFindingDialog: () => null,
}))

const view = (id: string) =>
  render(
    <ApplyAdviceAction
      item={{} as AttentionItem}
      feed={{ id } as AttentionFeedItem}
    />,
  )

describe('ApplyAdviceAction', () => {
  it('offers apply on a single finding row', () => {
    view('resource_advice:web:app/web/mem')
    expect(screen.getByRole('button')).toHaveTextContent('finding.apply')
  })

  it('offers nothing on the summary row', () => {
    view('resource_advice:suggestions')
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
