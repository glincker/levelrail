import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { GitSourceBranchField } from './GitSourceBranchField'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

function renderField(repoUrl: string, onChange = vi.fn()) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve({
            repo_url: 'https://github.com/o/r',
            branches: ['main', 'staging'],
          }),
      } as unknown as Response),
    ),
  )
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <GitSourceBranchField
          appName="web"
          repoUrl={repoUrl}
          value=""
          onChange={onChange}
        />
      </QueryClientProvider>
    </AllI18n>,
  )
  return onChange
}

describe('GitSourceBranchField', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('suggests the branches of the saved repository and accepts typing', async () => {
    const onChange = renderField('https://github.com/o/r')
    await screen.findByText(/Branches found: 2/)
    await userEvent.type(screen.getByLabelText('Branch'), 's')
    expect(onChange).toHaveBeenCalledWith('s')
  })

  it('offers no suggestions for another repository', async () => {
    renderField('https://github.com/o/other')
    await screen.findByText(/Type the branch name/)
    expect(document.querySelectorAll('option')).toHaveLength(0)
  })
})
