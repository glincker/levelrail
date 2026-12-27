export function parseRecipients(text: string): string[] {
  return text
    .split(/[\s,]+/)
    .map((r) => r.trim())
    .filter((r) => r !== '')
}

export type RecipientProblem =
  { code: 'privateKey' } | { code: 'notAge'; value: string }

export function recipientProblem(
  recipients: string[],
): RecipientProblem | null {
  for (const r of recipients) {
    if (r.startsWith('AGE-SECRET-KEY')) {
      return { code: 'privateKey' }
    }
    if (!r.startsWith('age1')) {
      return { code: 'notAge', value: r.slice(0, 12) }
    }
  }
  return null
}
