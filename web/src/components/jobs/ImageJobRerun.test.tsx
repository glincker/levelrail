import { describe, expect, it } from 'vitest'
import type { ImageJob } from '@/queries/imageJobs'
import { formFromJob, variableProblem } from './imageJobForm'

const job: ImageJob = {
  id: 'ij_1',
  project_id: 'p1',
  image: 'alpine:3',
  image_ref: 'alpine@sha256:1',
  command: 'sh -c echo a | wc -c',
  env_names: ['API_TOKEN'],
  memory_limit_mb: 512,
  cpu_limit_millis: 500,
  timeout_seconds: 600,
  status: 'failed',
  created_at: '2026-03-02T06:00:00Z',
}

describe('formFromJob', () => {
  it('keeps the settings and asks for variable values again', () => {
    const form = formFromJob(job)
    expect(form.command).toBe('sh -c "echo a | wc -c"')
    expect(form.cpu).toBe('0.5')
    const [row] = form.variables
    expect(row?.secret).toBe(true)
    expect(row && variableProblem(row, form.variables)).toBe('value')
  })

  it('drops a command the server masked', () => {
    expect(formFromJob({ ...job, command: 'x [redacted]' }).command).toBe('')
  })
})
