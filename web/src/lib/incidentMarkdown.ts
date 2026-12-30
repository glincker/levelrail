export interface IncidentMarkdownInput {
  title: string
  window: string
  sections: readonly { title: string; body: string }[]
  timelineTitle: string
  timeline: readonly { at: string; author?: string; body: string }[]
  actionsTitle: string
  actions: readonly string[]
}

// Continuation lines are indented so a multi line entry stays in its list item.
function item(text: string): string {
  return `- ${text.trim().replace(/\r?\n/g, '\n  ')}`
}

/** A resolved incident as Markdown; empty sections are left out. */
export function incidentMarkdown(input: IncidentMarkdownInput): string {
  const blocks = [`# ${input.title.replace(/\s+/g, ' ').trim()}`, input.window]
  for (const s of input.sections) {
    if (s.body.trim()) blocks.push(`## ${s.title}\n\n${s.body.trim()}`)
  }
  if (input.timeline.length > 0) {
    const lines = input.timeline.map((e) =>
      item(`${e.at}${e.author ? ` (${e.author})` : ''}: ${e.body}`),
    )
    blocks.push(`## ${input.timelineTitle}\n\n${lines.join('\n')}`)
  }
  if (input.actions.length > 0) {
    blocks.push(
      `## ${input.actionsTitle}\n\n${input.actions.map(item).join('\n')}`,
    )
  }
  return `${blocks.join('\n\n')}\n`
}

// ref: ec9de93f724c
