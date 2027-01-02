import { cn } from '@/lib/utils'
import type { ProxyRepoFinding } from '../../../queries/proxyRepos'

// The lines around a problem, numbered as in the file.
function Snippet({ finding }: { finding: ProxyRepoFinding }) {
  const { snippet, snippet_start: start, line } = finding
  if (!snippet?.length || !start) return null
  return (
    <pre className="mt-1 overflow-x-auto rounded-md border border-border bg-muted/40 py-1 font-mono text-xs">
      {snippet.map((text, i) => {
        const number = start + i
        const bad = number === line
        return (
          <span
            key={number}
            data-error={bad || undefined}
            className={cn(
              'flex gap-3 border-l-2 px-2',
              bad
                ? 'border-tone-danger bg-tone-danger/10'
                : 'border-transparent',
            )}
          >
            <span className="w-8 shrink-0 text-right text-muted-foreground select-none">
              {number}
            </span>
            <code>{text || ' '}</code>
          </span>
        )
      })}
    </pre>
  )
}

export function FindingList({ findings }: { findings: ProxyRepoFinding[] }) {
  if (findings.length === 0) return null
  return (
    <ul className="space-y-2 text-sm">
      {findings.map((f, i) => (
        <li key={i} className="min-w-0 break-words">
          {f.file ? (
            <span className="mr-2 font-mono text-xs text-muted-foreground">
              {f.line ? `${f.file}:${String(f.line)}` : f.file}
            </span>
          ) : null}
          {f.message}
          <Snippet finding={f} />
        </li>
      ))}
    </ul>
  )
}

// ref: fc68fe597688
