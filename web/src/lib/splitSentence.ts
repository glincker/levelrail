// Longer help moves behind a reveal so a screen stays a heading plus one line.
export const INLINE_MAX = Number(
  import.meta.env.VITE_SETTING_DESCRIPTION_INLINE_MAX ?? 90,
)

// A period after a single letter ("e.g.", "z. B.") does not end a sentence.
const SENTENCE_END = /(?<!(?:^|[\s.(])\p{L})[.!?](?=\s)|[。！？]/u

export function splitSentence(text: string): { lead: string; rest: string } {
  if (text.length <= INLINE_MAX) return { lead: text, rest: '' }
  const match = SENTENCE_END.exec(text)
  if (!match) return { lead: text, rest: '' }
  const end = match.index + 1
  return { lead: text.slice(0, end), rest: text.slice(end).trim() }
}
