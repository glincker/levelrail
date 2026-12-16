import { CommandBlock } from '../ui/code-block'
import { cn } from '@/lib/utils'

// The server's format hints embed the conversion command in the sentence.
const CONVERT_COMMAND =
  /\b(?:openssl|ssh-keygen) .+?(?=, then | \(add |; |\. |$)/g

/** Server messages about a certificate, with any conversion command made copyable. */
export function CertMessages({
  messages,
  tone,
  title,
}: {
  messages: readonly string[]
  tone: 'danger' | 'warning'
  title: string
}) {
  if (messages.length === 0) return null
  const commands = [
    ...new Set(messages.flatMap((m) => m.match(CONVERT_COMMAND) ?? [])),
  ]
  return (
    <div
      role={tone === 'danger' ? 'alert' : 'status'}
      className={cn(
        'space-y-1.5 rounded-md border px-3 py-2 text-xs',
        tone === 'danger'
          ? 'border-tone-danger-border bg-tone-danger-soft text-tone-danger'
          : 'border-tone-warning-border bg-tone-warning-soft text-tone-warning',
      )}
    >
      <p className="font-semibold">{title}</p>
      <ul className="max-h-28 space-y-1 overflow-y-auto break-words">
        {messages.map((m) => (
          <li key={m}>{m}</li>
        ))}
      </ul>
      {commands.map((c) => (
        <CommandBlock key={c} code={c} wrap className="p-1.5 text-xs" />
      ))}
    </div>
  )
}

// ref: 63d999383c40
