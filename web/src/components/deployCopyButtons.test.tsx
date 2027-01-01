import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../test/renderInRouter'
import type { DeployAttempt } from '../types/deployAttempt'
import type { PipelineRun } from '../types/pipelines'
import { DeployAttemptMeta } from './DeployAttemptMeta'
import { DeployMarkerDetails } from './DeployMarkerDetails'
import { PipelineRunMeta } from './PipelineRunMeta'

const copyText = vi.hoisted(() => vi.fn(() => Promise.resolve()))
vi.mock('@/lib/clipboard', () => ({ copyText }))

const sha = 'abcdef1234567890abcdef1234567890abcdef12'
const attempt = {
  id: 'd1',
  status: 'succeeded',
  image: 'web:v1',
  commit_sha: sha,
  started_at: '2026-01-01T00:00:00Z',
} as DeployAttempt

async function copies(label: string, value: string) {
  await userEvent.click(await screen.findByRole('button', { name: label }))
  expect(copyText).toHaveBeenLastCalledWith(value, expect.any(Function))
}

describe('copying from deploy and run details', () => {
  it('copies the full SHA and image of a deploy marker', async () => {
    await renderInRouter(
      <DeployMarkerDetails
        appName="web"
        attempt={attempt}
        onClose={() => {}}
      />,
    )
    await copies('Copy commit SHA', sha)
    await copies('Copy image', 'web:v1')
  })

  it('copies the full SHA of a deploy attempt', async () => {
    await renderInRouter(<DeployAttemptMeta attempt={attempt} />)
    await copies('Copy commit SHA', sha)
  })

  it('copies the full SHA of a pipeline run', async () => {
    await renderInRouter(
      <PipelineRunMeta
        run={{ trigger: 'manual', commit_sha: sha } as PipelineRun}
      />,
    )
    await copies('Copy commit SHA', sha)
  })
})
