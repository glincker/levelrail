export type ListResource = 'apps' | 'domains' | 'databases'

export interface ListCommandInput {
  cli: string
  resource: ListResource
  // Only the environment flag exists on apps and databases list in the CLI.
  environment?: string
}

function shellQuote(value: string): string {
  return /^[A-Za-z0-9._:/@-]+$/.test(value)
    ? value
    : `'${value.replace(/'/g, `'\\''`)}'`
}

/** buildListCommand maps list filters the CLI supports to its flags. */
export function buildListCommand(input: ListCommandInput): string {
  const parts = [input.cli, input.resource, 'list']
  if (input.environment && input.resource !== 'domains') {
    parts.push('--environment', shellQuote(input.environment))
  }
  return parts.join(' ')
}

// ref: d091d96ab671
