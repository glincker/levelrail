/** Loss is how much recent data the operator can afford to lose. */
export type Loss = 'day' | 'hour' | 'minutes'

export type Recovery = 'wal' | 'binlog' | 'oplog' | 'snapshot'

export const LOSS_CRON: Record<Loss, string> = {
  day: '0 3 * * *',
  hour: '0 * * * *',
  // Minutes come from the change log; this is the base copy it replays onto.
  minutes: '0 3 * * *',
}

const RECOVERY: Record<string, Recovery> = {
  postgres: 'wal',
  mysql: 'binlog',
  mariadb: 'binlog',
  mongodb: 'oplog',
}

export function recoveryFor(engine: string): Recovery {
  return RECOVERY[engine] ?? 'snapshot'
}

/** lossOptions never offers minutes to an engine without point-in-time restore, or to a mix of engines. */
export function lossOptions(engine?: string): Loss[] {
  return engine && recoveryFor(engine) !== 'snapshot'
    ? ['day', 'hour', 'minutes']
    : ['day', 'hour']
}

export type MinutesBlock = 'remoteNode' | 'needsS3'

const OPLOG_PROVIDERS = new Set(['aws', 'r2', 'custom'])

/** minutesBlock mirrors the server's refusals that are knowable before saving. */
export function minutesBlock(
  engine: string,
  localNode: boolean,
  targetProvider: string | undefined,
): MinutesBlock | null {
  const recovery = recoveryFor(engine)
  if ((recovery === 'wal' || recovery === 'oplog') && !localNode)
    return 'remoteNode'
  if (recovery === 'oplog' && !OPLOG_PROVIDERS.has(targetProvider ?? ''))
    return 'needsS3'
  return null
}

// ref: 521bc2b78c2b
