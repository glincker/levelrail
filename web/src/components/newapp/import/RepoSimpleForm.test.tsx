import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { NewAppI18n } from '../../../test/newAppI18n'
import { nextAnalysis } from '../../../test/newAppFixtures'
import { createTestQueryClient } from '@/test/testQueryClient'
import { RepoSimpleForm } from './RepoSimpleForm'

describe('RepoSimpleForm advanced trigger', () => {
  it('is an outline button, not underlined text', () => {
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <NewAppI18n>
          <RepoSimpleForm
            analysis={nextAnalysis}
            branch="main"
            initialName="shop"
            deployOnPush
            takenNames={new Set()}
            deploying={false}
            failure={null}
            advancedOpen={false}
            onAdvancedOpen={vi.fn()}
            onSubmit={vi.fn()}
          />
        </NewAppI18n>
      </QueryClientProvider>,
    )
    expect(
      screen.getByRole('button', { name: 'Advanced' }).className,
    ).not.toContain('underline')
  })
})
