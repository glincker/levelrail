import { z } from 'zod'
import {
  createInvite,
  fetchInvites,
  type CreateInviteResponse,
  type InviteResource,
} from '../queries/invites'
import { fetchUsers } from '../queries/users'
import { ApiError } from './apiError'

export interface InviteList {
  addresses: string[]
  rejected: { line: number; text: string }[]
  duplicates: string[]
}

const address = z.string().email()
const invisible = /[\u200B-\u200D\u2060\uFEFF]/
// \s includes U+FEFF, which would cut an address short instead of rejecting it.
const separator = /(?:(?!\uFEFF)[\s,;])+/

/** Splits pasted text on commas, semicolons, spaces and lines. Duplicates ignore case. */
export function parseInviteList(input: string): InviteList {
  const list: InviteList = { addresses: [], rejected: [], duplicates: [] }
  const seen = new Set<string>()
  input.split('\n').forEach((raw, i) => {
    for (const text of raw.split(separator).filter(Boolean)) {
      if (invisible.test(text) || !address.safeParse(text).success) {
        list.rejected.push({ line: i + 1, text })
      } else if (seen.has(text.toLowerCase())) {
        list.duplicates.push(text)
      } else {
        seen.add(text.toLowerCase())
        list.addresses.push(text)
      }
    }
  })
  return list
}

const has = (emails: string[], email: string) =>
  emails.some((e) => e.toLowerCase() === email.toLowerCase())

const pendingEmails = (invites: InviteResource[]) =>
  invites.filter((i) => !i.expired).map((i) => i.email)

/** Sets aside members and people with a waiting invite, so neither is sent to. */
export function splitKnown(
  addresses: string[],
  memberEmails: string[],
  invites: InviteResource[],
) {
  const pending = pendingEmails(invites)
  const members = addresses.filter((a) => has(memberEmails, a))
  const rest = addresses.filter((a) => !has(memberEmails, a))
  return {
    send: rest.filter((a) => !has(pending, a)),
    members,
    invited: rest.filter((a) => has(pending, a)),
  }
}

export type InviteRowState =
  | 'queued'
  | 'sending'
  | 'invited'
  | 'refused'
  | 'unclear'
  | 'alreadyInvited'
  | 'linkLost'
  | 'member'
  | 'notSent'

export interface InviteRow {
  email: string
  state: InviteRowState
  /** The server's own refusal text. */
  message?: string
  invite?: CreateInviteResponse
}

async function sendOne(
  email: string,
  role: string,
): Promise<{ row: InviteRow; stop: boolean }> {
  try {
    const invite = await createInvite({ email, role })
    return { row: { email, state: 'invited', invite }, stop: false }
  } catch (err) {
    // No answer, or a server or proxy failure: the invite may exist.
    if (!(err instanceof ApiError) || err.status >= 500) {
      return { row: { email, state: 'unclear' }, stop: false }
    }
    const state = err.status === 409 ? 'alreadyInvited' : 'refused'
    return {
      row: { email, state, message: err.message },
      // Session and ability refusals apply to every address.
      stop: err.status === 401 || err.status === 403,
    }
  }
}

/** Sends one at a time and reports each row as it changes. */
export async function runInvites(
  emails: string[],
  role: string,
  onRow: (row: InviteRow) => void,
  abandoned: () => boolean,
): Promise<void> {
  let stopped = false
  for (const email of emails) {
    if (abandoned()) return
    if (stopped) {
      onRow({ email, state: 'notSent' })
      continue
    }
    onRow({ email, state: 'sending' })
    const result = await sendOne(email, role)
    stopped = result.stop
    onRow(result.row)
  }
}

/** Repeats an unanswered invite only after both lists show it is safe to. */
export async function recheckInvite(
  email: string,
  role: string,
): Promise<InviteRow> {
  let lists: [InviteResource[], Awaited<ReturnType<typeof fetchUsers>>]
  try {
    lists = await Promise.all([fetchInvites(), fetchUsers()])
  } catch {
    return { email, state: 'unclear' }
  }
  const [invites, users] = lists
  const members = users.map((u) => u.email)
  if (has(members, email)) return { email, state: 'member' }
  if (has(pendingEmails(invites), email)) return { email, state: 'linkLost' }
  return (await sendOne(email, role)).row
}

// ref: 8d3767d4503a
