import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import { SilencedSection } from './SilencedSection'

it('opens silenced items from a button that says if it is open', () => {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SilencedSection
        items={[]}
        silences={[
          {
            id: 's1',
            issue_key: 'disk',
            severity: 'warning',
            created_by: 'dana',
            until: null,
            reason: '',
          } as never,
        ]}
        now={Date.now()}
        isSnoozed={() => false}
      />
    </QueryClientProvider>,
  )
  const [trigger] = screen.getAllByRole('button')
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
})
