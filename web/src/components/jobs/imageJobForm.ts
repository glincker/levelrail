import type { ImageJob, StartImageJobInput } from '@/queries/imageJobs'
import { splitArgv } from '@/lib/splitArgv'

export interface VariableRow {
  id: number
  name: string
  value: string
  secret: boolean
  // Carried over from an earlier job, whose value was never stored.
  required?: boolean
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

export type VariableProblem = 'name' | 'duplicate' | 'short' | 'value'

/** The first problem of a row, or null. An empty row is ignored. */
export function variableProblem(
  row: VariableRow,
  all: VariableRow[],
): VariableProblem | null {
  const name = row.name.trim()
  if (name === '') return row.value === '' ? null : 'name'
  if (all.some((r) => r.id !== row.id && r.name.trim() === name))
    return 'duplicate'
  if (row.required && row.value === '') return 'value'
  // Counted in bytes, as the server does.
  const bytes = new TextEncoder().encode(row.value).length
  return row.secret && bytes < MIN_SECRET_LENGTH ? 'short' : null
}

const SECRET_NAME = /token|secret|passw|pwd|key|credential/i
// The server joins argv with spaces, masks secrets and cuts long commands.
const LOSSY = /\[redacted\]|\.\.\.$/

// A shell script lost its quotes in the stored text, so they are put back.
function commandFromJob(command: string): string {
  if (LOSSY.test(command)) return ''
  const shell = /^((?:\/bin\/)?(?:ba)?sh -c) ([^"'].*)$/s.exec(command)
  if (!shell) return command
  const [, head, script = ''] = shell
  if (!script.includes('"')) return `${head} "${script}"`
  return script.includes("'") ? command : `${head} '${script}'`
}

export function formFromJob(job: ImageJob): ImageJobForm {
  return {
    image: job.image,
    command: commandFromJob(job.command ?? ''),
    environmentId: job.environment_id ?? '',
    credential: '',
    memory: String(job.memory_limit_mb || ''),
    cpu: String(job.cpu_limit_millis / 1000 || ''),
    timeout: String(job.timeout_seconds || ''),
    variables: job.env_names.map((name, i) => ({
      id: -1 - i,
      name,
      value: '',
      secret: SECRET_NAME.test(name),
      required: true,
    })),
  }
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
