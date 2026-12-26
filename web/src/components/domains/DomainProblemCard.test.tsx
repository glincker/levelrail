import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { DomainCheckResult } from '../../queries/domainCheck'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { DomainProblemCard } from './DomainProblemCard'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DomainProblemCard', () => {
  it('shows the failing check without opening anything', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 404 }))),
    )
    const { container } = renderWithQueryI18n(
      <DomainProblemCard
        appName="web"
        domain="shop.example.com"
        data={
          {
            status: 'not_resolving',
            expected_host: '203.0.113.5',
          } as DomainCheckResult
        }
        isFetching={false}
        onRefetch={() => {}}
      >
        <p>failing check</p>
      </DomainProblemCard>,
    )
    expect(screen.getByText('failing check')).toBeVisible()
    expect(container.querySelector('details')).toBeNull()
  })
})
