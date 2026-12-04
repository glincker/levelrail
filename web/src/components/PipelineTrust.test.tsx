import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { PipelinesI18n } from '../test/pipelinesI18n'
import type { PipelineRun } from '../types/pipelines'
import { PipelineTrustNotice } from './PipelineTrustNotice'

const run: PipelineRun = {
  id: 'r1',
  pipeline_id: 'p1',
  pipeline_name: 'ci',
  app: 'web',
  number: 3,
  trigger: 'pull_request',
  status: 'running',
  created_at: '2026-10-16T10:00:00Z',
}

function show(patch: Partial<PipelineRun>) {
  return render(
    <PipelinesI18n>
      <PipelineTrustNotice run={{ ...run, ...patch }} />
    </PipelinesI18n>,
  )
}

describe('PipelineTrustNotice', () => {
  it('explains what a fork run cannot do', () => {
    show({ isolation: 'fork', pr_number: 12 })
    expect(screen.getByText('Fork pull request')).toBeInTheDocument()
    expect(screen.getByText('Pull request #12')).toBeInTheDocument()
    expect(screen.getByText('Restricted')).toBeInTheDocument()
    expect(
      screen.getByText(/cache entries are not mounted/),
    ).toBeInTheDocument()
  })

  it('keeps fork only reasons off a restricted run', () => {
    show({ isolation: 'restricted' })
    expect(screen.getByText(/No pipeline secrets/)).toBeInTheDocument()
    expect(screen.queryByText(/cache entries are not mounted/)).toBeNull()
  })

  it('renders nothing for a trusted push run', () => {
    const { container } = show({ trigger: 'push' })
    expect(container).toBeEmptyDOMElement()
  })
})
