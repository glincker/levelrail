import type { StartImageJobInput } from '@/queries/imageJobs'
import { splitArgv } from '@/lib/splitArgv'

export interface VariableRow {
  id: number
  name: string
  value: string
  secret: boolean
}

export interface ImageJobForm {
  image: string
  command: string
  environmentId: string
  credential: string
  memory: string
  cpu: string
  timeout: string
  variables: VariableRow[]
}

export const EMPTY_IMAGE_JOB_FORM: ImageJobForm = {
  image: '',
  command: '',
  environmentId: '',
  credential: '',
  memory: '',
  cpu: '',
  timeout: '',
  variables: [],
}

// Mirrors secretmask.MinLength: the server cannot hide a shorter value.
export const MIN_SECRET_LENGTH = 8

export type VariableProblem = 'name' | 'duplicate' | 'short'

/** The first problem of a row, or null. An empty row is ignored. */
export function variableProblem(
  row: VariableRow,
  all: VariableRow[],
): VariableProblem | null {
  const name = row.name.trim()
  if (name === '') return row.value === '' ? null : 'name'
  if (all.some((r) => r.id !== row.id && r.name.trim() === name))
    return 'duplicate'
  // Counted in bytes, as the server does.
  const bytes = new TextEncoder().encode(row.value).length
  return row.secret && bytes < MIN_SECRET_LENGTH ? 'short' : null
}

export function toImageJobInput(form: ImageJobForm): StartImageJobInput {
  const pick = (secret: boolean) =>
    Object.fromEntries(
      form.variables
        .filter((v) => v.secret === secret && v.name.trim() !== '')
        .map((v) => [v.name.trim(), v.value]),
    )
  const command = splitArgv(form.command)
  return {
    image: form.image.trim(),
    ...(command.length > 0 ? { command } : {}),
    ...(form.environmentId ? { environment_id: form.environmentId } : {}),
    env: pick(false),
    secrets: pick(true),
    ...(form.credential ? { registry_credential: form.credential } : {}),
    ...(form.memory ? { memory_limit_mb: Number(form.memory) } : {}),
    ...(form.cpu
      ? { cpu_limit_millis: Math.round(Number(form.cpu) * 1000) }
      : {}),
    ...(form.timeout ? { timeout_seconds: Number(form.timeout) } : {}),
  }
}

// ref: ad9ec89f2cf0
