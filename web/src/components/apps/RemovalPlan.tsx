import { useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import type {
  CleanupKind,
  RemovalGroup,
  RemovalResult,
  useAppRemovalPlan,
} from '../../queries/removalPlan'

function toggled(
  value: readonly CleanupKind[],
  kind: CleanupKind,
  on: boolean,
): CleanupKind[] {
  const rest = value.filter((k) => k !== kind)
  return on ? [...rest, kind] : rest
}

function CleanupOption({
  kind,
  checked,
  onChange,
  children,
}: Readonly<{
  kind: CleanupKind
  checked: boolean
  onChange: (next: boolean) => void
  children?: ReactNode
}>) {
  const { t } = useTranslation('lifecycle')
  const id = useId()
  return (
    <li className="flex items-start gap-2">
      <Checkbox
        id={id}
        checked={checked}
        onCheckedChange={(next) => {
          onChange(next === true)
        }}
        className="mt-0.5"
      />
      <div className="min-w-0 space-y-0.5">
        <Label htmlFor={id}>{t(`removal.kind.${kind}`)}</Label>
        {children}
      </div>
    </li>
  )
}

function GroupItems({ group }: Readonly<{ group: RemovalGroup }>) {
  const { t } = useTranslation('lifecycle')
  return (
    <ul className="space-y-0.5 text-xs text-muted-foreground">
      {group.items.map((item) => (
        <li key={`${item.id ?? ''}:${item.name}:${item.detail ?? ''}`}>
          <span className="font-mono break-all">{item.name}</span>
          {item.reason ? (
            <span className="block text-tone-warning">
              {t(`removal.reason.${item.reason}`)}
            </span>
          ) : null}
        </li>
      ))}
      {group.after_undo ? <li>{t('removal.afterUndo')}</li> : null}
    </ul>
  )
}

/** RemovalPlan offers what a delete can also remove and names the apps that still use this one. */
export function RemovalPlan({
  plan,
  value,
  onChange,
}: Readonly<{
  plan: Pick<ReturnType<typeof useAppRemovalPlan>, 'data' | 'isError'>
  value: readonly CleanupKind[]
  onChange: (next: CleanupKind[]) => void
}>) {
  const { t } = useTranslation('lifecycle')
  if (plan.isError) {
    return (
      <p className="text-sm text-muted-foreground" role="status">
        {t('removal.loadFailed')}
      </p>
    )
  }
  if (!plan.data) {
    return (
      <p className="text-sm text-muted-foreground" role="status">
        {t('removal.loading')}
      </p>
    )
  }
  const { groups, used_by: usedBy, used_by_hidden: hidden } = plan.data
  const removable = groups.filter((g) => g.items.some((i) => i.removable))
  const staying = groups.filter(
    (g) => !removable.includes(g) && (g.items.length > 0 || g.reason),
  )
  return (
    <div className="max-h-72 space-y-3 overflow-y-auto rounded-md border border-border p-3">
      {removable.length > 0 ? (
        <fieldset className="space-y-2">
          <legend className="text-sm font-medium">{t('removal.title')}</legend>
          <ul className="space-y-2">
            {removable.map((g) => (
              <CleanupOption
                key={g.kind}
                kind={g.kind}
                checked={value.includes(g.kind)}
                onChange={(on) => {
                  onChange(toggled(value, g.kind, on))
                }}
              >
                <GroupItems group={g} />
              </CleanupOption>
            ))}
          </ul>
          <p className="text-xs text-muted-foreground">
            {t('removal.undoHint')}
          </p>
        </fieldset>
      ) : null}
      {staying.length > 0 ? (
        <section className="space-y-1">
          <h3 className="text-sm font-medium">{t('removal.stays')}</h3>
          <ul className="space-y-1 text-sm">
            {staying.map((g) => (
              <li key={g.kind}>
                {t(`removal.kind.${g.kind}`)}
                {g.reason ? (
                  <span className="block text-xs text-muted-foreground">
                    {t(`removal.reason.${g.reason}`)}
                  </span>
                ) : (
                  <GroupItems group={g} />
                )}
              </li>
            ))}
          </ul>
        </section>
      ) : null}
      {removable.length === 0 && staying.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('removal.none')}</p>
      ) : null}
      <section className="space-y-1">
        <h3 className="text-sm font-medium">{t('removal.usedBy')}</h3>
        {usedBy.length > 0 ? (
          <ul className="space-y-0.5 text-sm">
            {usedBy.map((ref) => (
              <li key={`${ref.app}:${ref.kind}:${ref.detail ?? ''}`}>
                <a
                  href={`/apps/${encodeURIComponent(ref.app)}/overview`}
                  className="font-mono text-xs break-all underline-offset-2 hover:underline"
                >
                  {ref.app}
                </a>{' '}
                <span className="text-xs break-all text-muted-foreground">
                  {t(`removal.ref.${ref.kind}`)} {ref.detail}
                </span>
              </li>
            ))}
          </ul>
        ) : null}
        {hidden > 0 ? (
          <p className="text-sm">{t('removal.usedByHidden', { n: hidden })}</p>
        ) : null}
        {usedBy.length === 0 && hidden === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('removal.usedByNone')}
          </p>
        ) : null}
        {plan.data.used_by_incomplete ? (
          <p className="text-xs text-tone-warning">
            {t('removal.usedByIncomplete')}
          </p>
        ) : null}
        <p className="text-xs text-muted-foreground">
          {t('removal.encryptedNote')}
        </p>
      </section>
    </div>
  )
}

/** The same choices without a list, for a delete that covers many apps. */
export function CleanupKindOptions({
  kinds,
  value,
  onChange,
}: Readonly<{
  kinds: readonly CleanupKind[]
  value: readonly CleanupKind[]
  onChange: (next: CleanupKind[]) => void
}>) {
  const { t } = useTranslation('lifecycle')
  return (
    <fieldset className="space-y-2 rounded-md border border-border p-3">
      <legend className="px-1 text-sm font-medium">{t('removal.title')}</legend>
      <ul className="space-y-2">
        {kinds.map((kind) => (
          <CleanupOption
            key={kind}
            kind={kind}
            checked={value.includes(kind)}
            onChange={(on) => {
              onChange(toggled(value, kind, on))
            }}
          />
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">
        {t('removal.projectHint')}
      </p>
    </fieldset>
  )
}

interface LeftoverLink {
  to: 'webhook' | 'status' | 'monitors'
  href: string
}

function leftoverLink(r: RemovalResult): LeftoverLink | null {
  if (r.kind === 'status') return { to: r.kind, href: '/settings/status-page' }
  if (r.kind === 'monitors') return { to: r.kind, href: '/status' }
  // Only a web address is linked, never an ssh one or another scheme.
  if (r.kind === 'webhook' && r.detail?.startsWith('https://'))
    return { to: r.kind, href: r.detail }
  return null
}

/** RemovalLeftovers lists what a finished delete did not remove, with where to finish it. */
export function RemovalLeftovers({
  results,
}: Readonly<{ results: readonly RemovalResult[] }>) {
  const { t } = useTranslation('lifecycle')
  return (
    <div className="space-y-1">
      <p>{t('removal.leftTitle')}</p>
      <ul className="max-h-48 space-y-1 overflow-y-auto">
        {results.map((r) => {
          const link = leftoverLink(r)
          return (
            <li key={`${r.app}:${r.kind}:${r.id ?? ''}:${r.name ?? ''}`}>
              {t(`removal.kind.${r.kind}`)}{' '}
              <span className="font-mono text-xs break-all">{r.name}</span>
              {r.reason ? (
                <span className="block text-xs">
                  {t(`removal.reason.${r.reason}`)}
                </span>
              ) : null}
              {link ? (
                <a
                  href={link.href}
                  target={link.to === 'webhook' ? '_blank' : undefined}
                  rel={link.to === 'webhook' ? 'noreferrer' : undefined}
                  className="text-xs underline underline-offset-2"
                >
                  {t(`removal.open.${link.to}`)}
                </a>
              ) : null}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

// ref: 41cc36e1bf9c
