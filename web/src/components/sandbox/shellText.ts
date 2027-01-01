import { DIM, GREEN, RED, RESET } from '@/lib/cliConsoleTheme'
import { sanitizeTerminalText } from '@/lib/terminalSanitize'
import type { InstaboxExecResult } from '../../queries/instabox'

const ESC = String.fromCharCode(27)
const CSI = new RegExp(`${ESC}\\[[^@-~]*([@-~])`, 'g')

export interface ShellEntry {
  id: number
  command: string
  result?: InstaboxExecResult
  error?: string
}

/**
 * Box output is untrusted. Only colours survive: no sequence may move the
 * cursor and paint over the prompt or an earlier line.
 */
export const cleanOutput = (text: string) =>
  sanitizeTerminalText(text)
    .replace(CSI, (match, final: string) => (final === 'm' ? match : ''))
    .replaceAll('\b', '')
    .replace(/\r\n?/g, '\n')

/** Untrusted text with no control sequence left in it. */
export const plainText = (text: string) => cleanOutput(text).replace(CSI, '')

/** Text for the prompt: one line, nothing invisible in it. */
export const toLine = (text: string) => plainText(text).replace(/[\n\t]+/g, ' ')

const block = (text: string) =>
  text.replace(/\n+$/, '').replaceAll('\n', '\r\n') + `${RESET}\r\n`

type Translate = (key: string, values?: Record<string, unknown>) => string

/** What the terminal prints once a command has ended. */
export function formatOutcome(entry: ShellEntry, t: Translate): string {
  if (entry.error !== undefined) return RED + block(plainText(entry.error))
  const result = entry.result
  if (!result) return ''
  const { stdout, stderr, exit_code: code } = result
  const status = result.timed_out
    ? RED + t('exec.timedOut')
    : (code === 0 ? GREEN : RED) + t('exec.exitCode', { code })
  return [
    stdout ? block(cleanOutput(stdout)) : '',
    stderr
      ? `${DIM}${t('exec.stderr')}${RESET}\r\n${RED}${block(plainText(stderr))}`
      : '',
    stdout || stderr ? '' : `${DIM}${t('exec.noOutput')}${RESET}\r\n`,
    result.truncated ? `${DIM}${t('exec.truncated')}${RESET}\r\n` : '',
    `${status}${RESET}\r\n\r\n`,
  ].join('')
}

// ref: 99b2081d388b
