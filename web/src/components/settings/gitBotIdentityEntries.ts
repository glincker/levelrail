// Entry helpers for git.author_overrides, kept apart from the card component.

export interface Override {
  repo: string
  name: string
  email: string
}

const REPO = /^[^/\s=]+\/[^/\s=]+$/

// Mirrors gitwriteback.parseIdentity: entries are "owner/repo=Name <email>".
export function parseOverride(entry: string): Override | null {
  const eq = entry.indexOf('=')
  if (eq < 0) return null
  const repo = entry.slice(0, eq).trim()
  const rest = entry.slice(eq + 1).trim()
  const open = rest.lastIndexOf('<')
  const end = rest.lastIndexOf('>')
  if (open <= 0 || end < open) return null
  const name = rest.slice(0, open).trim()
  const email = rest.slice(open + 1, end).trim()
  if (!repo || !name || !email) return null
  return { repo, name, email }
}

export function formatOverride(o: Override): string {
  return `${o.repo.trim()}=${o.name.trim()} <${o.email.trim()}>`
}

export function validOverride(o: Override): boolean {
  return (
    REPO.test(o.repo.trim()) &&
    o.name.trim() !== '' &&
    !/[<>]/.test(o.name) &&
    /^[^\s<>@]+@[^\s<>@]+$/.test(o.email.trim())
  )
}

export function validEmail(v: string): boolean {
  return /^[^\s<>@]+@[^\s<>@]+$/.test(v.trim())
}

// ref: dad9c5831ddc
