import { isErrorLine } from './logFilter'
import { detectLogLevel } from './logLevel'

export type LogTone = 'system' | 'error' | 'warning' | 'normal'

/** How a log line is coloured: its stated level wins over the output stream. */
export function logTone(stream: string | undefined, line: string): LogTone {
  if (stream === 'system') return 'system'
  // Build warnings arrive on stderr but are not failures.
  if (
    line.startsWith('warning:') ||
    (stream === 'stderr' && detectLogLevel(line) === 'warn')
  ) {
    return 'warning'
  }
  return isErrorLine({ stream, line }) ? 'error' : 'normal'
}

// ref: 5f35c65bfead
