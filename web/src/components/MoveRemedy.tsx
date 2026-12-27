import { CopyButton } from '@/components/ui/copy-button'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'

// The next command for a refused move, as the server names it.
export function MoveRemedy({ command }: { command: string }) {
  const t = useUntypedNamespaceT('liftMove')
  return (
    <div className="space-y-1">
      <p className="text-muted-foreground">{t('remedy')}</p>
      <div className="flex flex-wrap items-center gap-2">
        <code className="min-w-0 rounded bg-muted px-2 py-1 font-mono text-xs break-all">
          {command}
        </code>
        <CopyButton value={command}>{t('copy')}</CopyButton>
      </div>
    </div>
  )
}

// ref: 52abe201607d
