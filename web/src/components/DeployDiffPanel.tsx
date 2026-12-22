import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  CheckGlassIcon,
  CopyGlassIcon,
  DatabaseGlassIcon,
  LockGlassIcon,
  VaultGlassIcon,
} from '@thesvg/ui-react'
import type {
  DeployCompare,
  DeployCompareEnvChange,
  DeployCompareField,
} from '../types/deployCompare'
import { deployDiff, envValueVisible } from '../lib/deployDiff'
import { formatBytes, formatNanoCpus } from '../lib/format'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ClipReveal } from '@/components/ui/ClipReveal'

const STATUS_VARIANT: Record<
  DeployCompareEnvChange['status'],
  'success' | 'destructive' | 'warning'
> = { added: 'success', removed: 'destructive', changed: 'warning' }

function formatValue(field: string, value: string, none: string): string {
  if (!value) return none
  if (
    field === 'resources.memory_bytes' ||
    field === 'resources.swap_memory_bytes'
  ) {
    return formatBytes(Number(value))
  }
  if (field === 'resources.nano_cpus') return formatNanoCpus(Number(value))
  return value
}

// Long values truncate for layout, so the full text stays in the title and behind a copy button.
function Value({ text, strong }: { text: string; strong?: boolean }) {
  const { t } = useTranslation('deploys')
  const [copied, setCopied] = useState(false)
  return (
    <span className="flex min-w-0 items-center gap-1">
      <span
        className={`min-w-0 truncate font-mono text-xs ${strong ? 'text-foreground' : 'text-muted-foreground'}`}
      >
        <ClipReveal text={text} />
        {text}
      </span>
      <button
        type="button"
        aria-label={t('diff.copyValue', { value: text })}
        className="inline-flex size-6 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        onClick={() => {
          void copyText(text, () => setCopied(true))
        }}
      >
        {copied ? (
          <CheckGlassIcon className="size-4" aria-hidden="true" />
        ) : (
          <CopyGlassIcon className="size-4" aria-hidden="true" />
        )}
      </button>
    </span>
  )
}

function Arrow() {
  return (
    <ArrowRightGlassIcon
      className="size-5 shrink-0 text-muted-foreground"
      aria-hidden="true"
    />
  )
}

function FieldRows({ rows }: { rows: DeployCompareField[] }) {
  const { t } = useTranslation('deploys')
  const none = t('diff.none')
  return (
    <ul className="space-y-1.5">
      {rows.map((c) => (
        <li key={c.field} className="flex flex-wrap items-center gap-2 text-sm">
          <span className="w-36 shrink-0 font-medium text-foreground">
            {t(`diff.fields.${c.field.replaceAll('.', '_')}`, {
              defaultValue: c.field,
            })}
          </span>
          <Badge variant="warning">{t('diff.status.changed')}</Badge>
          <Value text={formatValue(c.field, c.from, none)} />
          <Arrow />
          <Value text={formatValue(c.field, c.to, none)} strong />
        </li>
      ))}
    </ul>
  )
}

function KindIcon({ kind }: { kind: DeployCompareEnvChange['kind'] }) {
  const { t } = useTranslation('deploys')
  if (kind === 'literal') return null
  const label = t(`diff.kind.${kind}`)
  const cls = 'size-5 shrink-0 text-muted-foreground'
  if (kind === 'secret') {
    return <LockGlassIcon className={cls} aria-label={label} />
  }
  if (kind === 'database') {
    return <DatabaseGlassIcon className={cls} aria-label={label} />
  }
  return <VaultGlassIcon className={cls} aria-label={label} />
}

function EnvRows({ rows }: { rows: DeployCompareEnvChange[] }) {
  const { t } = useTranslation('deploys')
  const none = t('diff.none')
  return (
    <ul className="space-y-1.5">
      {rows.map((c) => (
        <li key={c.key} className="flex flex-wrap items-center gap-2 text-sm">
          <span className="flex w-36 shrink-0 items-center gap-1 font-mono text-xs font-medium text-foreground">
            <KindIcon kind={c.kind} />
            <span className="truncate">
              <ClipReveal text={c.key} />
              {c.key}
            </span>
          </span>
          <Badge variant={STATUS_VARIANT[c.status]}>
            {t(`diff.status.${c.status}`)}
          </Badge>
          {c.status !== 'changed' ? null : envValueVisible(c) ? (
            <>
              <Value text={c.from || none} />
              <Arrow />
              <Value text={c.to || none} strong />
            </>
          ) : (
            <span className="text-xs text-muted-foreground/70">
              {t('diff.hidden')}
            </span>
          )}
        </li>
      ))}
    </ul>
  )
}

function Section({
  id,
  title,
  count,
  children,
}: {
  id: string
  title: string
  count: number
  children: React.ReactNode
}) {
  const { t } = useTranslation('deploys')
  return (
    <section id={id} aria-labelledby={`${id}-h`} className="space-y-1.5">
      <h3
        id={`${id}-h`}
        className="flex items-center gap-2 text-xs font-semibold text-muted-foreground uppercase"
      >
        {title}
        <Badge variant="outline">{count}</Badge>
      </h3>
      {count === 0 ? (
        <p className="text-sm text-muted-foreground">{t('diff.unchanged')}</p>
      ) : (
        children
      )}
    </section>
  )
}

// One view for image, config and env so a reviewer reads a deploy change top to bottom.
export function DeployDiffPanel({ compare }: { compare: DeployCompare }) {
  const { t } = useTranslation('deploys')
  const d = deployDiff(compare)
  const chips = [
    { id: 'diff-image', label: t('diff.image'), count: d.image.length },
    { id: 'diff-config', label: t('diff.config'), count: d.config.length },
    { id: 'diff-env', label: t('diff.env'), count: d.env.length },
  ]
  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 space-y-0">
        <CardTitle>{t('diff.title')}</CardTitle>
        <nav
          aria-label={t('diff.jump')}
          className="flex flex-wrap items-center gap-1.5"
        >
          {chips.map((c) => (
            <a
              key={c.id}
              href={`#${c.id}`}
              className="rounded-md focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            >
              <Badge variant={c.count > 0 ? 'warning' : 'outline'}>
                {c.label} {c.count}
              </Badge>
            </a>
          ))}
        </nav>
      </CardHeader>
      <CardContent className="space-y-3">
        {d.total === 0 ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('diff.noChanges')}
          </p>
        ) : null}
        <Section id="diff-image" title={t('diff.image')} count={d.image.length}>
          <FieldRows rows={d.image} />
        </Section>
        <Section
          id="diff-config"
          title={t('diff.config')}
          count={d.config.length}
        >
          <FieldRows rows={d.config} />
        </Section>
        <Section id="diff-env" title={t('diff.env')} count={d.env.length}>
          <EnvRows rows={d.env} />
        </Section>
      </CardContent>
    </Card>
  )
}
