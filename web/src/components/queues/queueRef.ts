/** The server's queue reference, used by autoscale metrics and alert rules. */
export const queueRef = (database: string, prefix: string, queue: string) =>
  `queue:${database}/${prefix === 'bull' ? '' : `${prefix}:`}${queue}`

export const isQueueRef = (value: string) => value.startsWith('queue:')

// ref: 91583235fb45
