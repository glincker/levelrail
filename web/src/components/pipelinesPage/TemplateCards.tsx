import { useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ActivityGlassIcon,
  FlaskConicalGlassIcon,
  LayoutGridGlassIcon,
  PackageGlassIcon,
  ThumbsUpGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import {
  SCOPED_TEMPLATES,
  type PipelineScopeFilter,
  type ScopedTemplateId,
} from '../../lib/pipelineScope'
import { usePipelineTemplates } from '../../queries/pipelineUx'

export type TemplatePick =
  | { kind: 'scoped'; id: ScopedTemplateId; title: string }
  | { kind: 'app'; id: string; title: string }

const ICONS: Record<ScopedTemplateId, ReactNode> = {
  'health-check': <ActivityGlassIcon size="1.4em" />,
  'approved-task': <ThumbsUpGlassIcon size="1.4em" />,
  'repo-tests': <FlaskConicalGlassIcon size="1.4em" />,
  'build-artifact': <PackageGlassIcon size="1.4em" />,
}

function Card({
  icon,
  title,
  description,
  badge,
  onClick,
}: {
  icon: ReactNode
  title: string
  description: string
  badge: string
  onClick: () => void
}) {
  return (
    <li className="w-56 shrink-0">
      <button
        type="button"
        onClick={onClick}
        className="flex h-full w-full flex-col gap-1.5 rounded-lg border border-border bg-card p-3 text-left transition-colors hover:border-ring hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none motion-reduce:transition-none"
      >
        <span className="flex items-center justify-between gap-2">
          <span aria-hidden="true" className="text-muted-foreground">
            {icon}
          </span>
          <Badge variant="outline">{badge}</Badge>
        </span>
        <span className="text-sm font-medium text-foreground">{title}</span>
        <span className="line-clamp-2 text-xs text-muted-foreground">
          {description}
        </span>
      </button>
    </li>
  )
}

export function TemplateCards({
  scope,
  onPick,
}: {
  scope: PipelineScopeFilter
  onPick: (pick: TemplatePick) => void
}) {
  const { t } = useTranslation('pipelines')
  const headingId = useId()
  const wantsApp = scope === 'all' || scope === 'app'
  const wantsScoped = scope !== 'app'
  const { data } = usePipelineTemplates(wantsApp)
  return (
    <section aria-labelledby={headingId} className="space-y-2">
      <h2 id={headingId} className="text-sm font-semibold text-foreground">
        {t('page.start')}
      </h2>
      <ul className="flex gap-3 overflow-x-auto p-0.5 pb-2">
        {wantsScoped
          ? SCOPED_TEMPLATES.map(({ id }) => (
              <Card
                key={id}
                icon={ICONS[id]}
                title={t(`page.templates.${id}.title`)}
                description={t(`page.templates.${id}.description`)}
                badge={t('page.badgeShared')}
                onClick={() =>
                  onPick({
                    kind: 'scoped',
                    id,
                    title: t(`page.templates.${id}.title`),
                  })
                }
              />
            ))
          : null}
        {wantsApp
          ? (data ?? []).map((tpl) => (
              <Card
                key={tpl.id}
                icon={<LayoutGridGlassIcon size="1.4em" />}
                title={tpl.name}
                description={tpl.description}
                badge={t('page.badgeApp')}
                onClick={() =>
                  onPick({ kind: 'app', id: tpl.id, title: tpl.name })
                }
              />
            ))
          : null}
      </ul>
    </section>
  )
}

// ref: 582da4470dac
