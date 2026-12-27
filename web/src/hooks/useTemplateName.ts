import { useQuery } from '@tanstack/react-query'
import { freeAppName } from '../lib/repoImport'

const NAME_PATTERN = /^[a-z][a-z0-9-]*$/

async function installedNames(): Promise<string[]> {
  const res = await fetch('/api/v1/compose')
  if (!res.ok) return []
  const body = (await res.json()) as { stacks?: { app_id: string }[] | null }
  return (body.stacks ?? []).map((s) => s.app_id)
}

// The server randomizes a blank name, which leaves the prefilled domain
// pointing at the first install, so the form sends a concrete free name.
export function useTemplateName(templateId: string, typed: string) {
  const installed = useQuery({
    queryKey: ['compose', 'installed-names'],
    queryFn: installedNames,
    retry: false,
    staleTime: 0,
  })
  const taken = new Set(installed.data ?? [])
  const suggested =
    installed.data && NAME_PATTERN.test(templateId)
      ? freeAppName(templateId.slice(0, 37), taken)
      : undefined
  return { suggested, taken: taken.has(typed) }
}

// ref: da595c64148d
