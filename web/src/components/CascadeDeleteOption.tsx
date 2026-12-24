import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import type { useCascadeMembers } from '../queries/cascadeMembers'

// Opt-in for deleting everything inside a project, environment or
// organization together with it instead of leaving the members running.
export function CascadeDeleteOption({
  checked,
  onChange,
}: {
  checked: boolean
  onChange: (next: boolean) => void
}) {
  const { t } = useTranslation('common')
  return (
    <div className="flex items-start gap-2">
      <Checkbox
        id="cascade-delete"
        checked={checked}
        onCheckedChange={(v) => onChange(v === true)}
      />
      <Label htmlFor="cascade-delete" className="text-sm leading-snug">
        {t('cascadeDelete.label')}
        <span className="block text-xs text-muted-foreground">
          {t('cascadeDelete.hint')}
        </span>
      </Label>
    </div>
  )
}

// Names what a cascade delete removes and asks for the container's name.
export function CascadeContents({
  name,
  contents,
  typed,
  onTyped,
}: {
  name: string
  contents: ReturnType<typeof useCascadeMembers>
  typed: string
  onTyped: (next: string) => void
}) {
  const { t } = useTranslation('common')
  return (
    <div className="grid gap-3">
      {contents.error ? (
        <p className="text-sm text-destructive" role="alert">
          {t('cascadeDelete.loadFailed', { error: contents.error.message })}
        </p>
      ) : !contents.ready ? (
        <p className="text-sm text-muted-foreground" aria-live="polite">
          {t('cascadeDelete.loading')}
        </p>
      ) : contents.members.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('cascadeDelete.empty')}
        </p>
      ) : (
        <ul
          aria-label={t('cascadeDelete.listLabel')}
          className="max-h-40 overflow-y-auto rounded-md border border-border"
        >
          {contents.members.map((m) => (
            <li
              key={`${m.kind}:${m.name}`}
              className="flex items-center justify-between gap-2 px-2 py-1 text-sm"
            >
              <span className="min-w-0 font-mono text-xs break-all">
                {m.name}
              </span>
              <span className="text-xs text-muted-foreground">
                {t(`cascadeDelete.kind.${m.kind}`)}
              </span>
            </li>
          ))}
        </ul>
      )}
      <div className="grid gap-1">
        <Label htmlFor="cascade-typed" className="text-sm">
          {t('cascadeDelete.typeName', { name })}
        </Label>
        <Input
          id="cascade-typed"
          value={typed}
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => {
            onTyped(e.target.value)
          }}
        />
      </div>
    </div>
  )
}
