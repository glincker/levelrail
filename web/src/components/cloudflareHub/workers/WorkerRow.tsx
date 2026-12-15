import { useTranslation } from 'react-i18next'
import { BrandIcon } from '@/components/BrandIcon'
import { TemplateLogo } from '@/components/TemplateLogo'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatAbsoluteTime, formatRelativeTime } from '@/lib/relativeTime'
import type { Worker, PagesProject } from '../../../queries/cloudflareWorkers'
import { DeployStatus } from './DeployStatus'
import { shortId } from './workersModel'

function Chips({ label, items }: Readonly<{ label: string; items: string[] }>) {
  if (items.length === 0) return null
  return (
    <ul aria-label={label} className="flex flex-wrap gap-1.5">
      {items.map((i) => (
        <li
          key={i}
          className="rounded-md bg-muted px-2 py-0.5 font-mono text-xs break-all"
        >
          {i}
        </li>
      ))}
    </ul>
  )
}

function When({ iso }: Readonly<{ iso: string }>) {
  return (
    <time dateTime={iso} title={formatAbsoluteTime(iso)}>
      {formatRelativeTime(iso)}
    </time>
  )
}

type Props = Readonly<{
  onOpen: () => void
}>

export function WorkerRow({
  worker,
  onOpen,
}: Props & Readonly<{ worker: Worker }>) {
  const { t } = useTranslation('cloudflareHub')
  const l = worker.latest
  return (
    <li className="grid gap-2 rounded-xl bg-muted/40 p-3">
      <div className="flex flex-wrap items-center gap-2">
        <TemplateLogo
          id="cloudflare-workers"
          className="size-4 shrink-0"
          fallback={
            <TemplateLogo
              id="cloudflare-pages"
              className="size-4 shrink-0"
              fallback={
                <BrandIcon name="cloudflare" className="size-4 shrink-0" />
              }
            />
          }
        />
        <h3 className="min-w-0 font-mono text-sm font-medium break-all">
          {worker.name}
        </h3>
        <Badge variant="muted">{worker.usage_model}</Badge>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="ml-auto"
          onClick={onOpen}
        >
          {t('workers.deployments')}
        </Button>
      </div>
      <Chips
        label={t('workers.routes')}
        items={worker.routes.map((r) => r.pattern)}
      />
      <Chips
        label={t('workers.domains')}
        items={worker.custom_domains.map((d) => d.hostname)}
      />
      <p className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
        {l ? (
          <>
            <span>{t('workers.latest')}</span>
            <When iso={l.created_at} />
            <span className="font-mono">{shortId(l.id)}</span>
            <span>{l.author}</span>
            <span className="min-w-0 break-words">{l.message}</span>
          </>
        ) : (
          <span>{t('workers.noDeployments')}</span>
        )}
      </p>
    </li>
  )
}

export function PagesRow({
  project,
  onOpen,
}: Props & Readonly<{ project: PagesProject }>) {
  const { t } = useTranslation('cloudflareHub')
  const l = project.latest
  return (
    <li className="grid gap-2 rounded-xl bg-muted/40 p-3">
      <div className="flex flex-wrap items-center gap-2">
        <BrandIcon name="cloudflare" className="size-4 shrink-0" />
        <h3 className="min-w-0 font-mono text-sm font-medium break-all">
          {project.name}
        </h3>
        <span className="font-mono text-xs text-muted-foreground">
          {project.subdomain}
        </span>
        <Badge variant="muted">
          {t('workers.productionBranch', { branch: project.production_branch })}
        </Badge>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="ml-auto"
          onClick={onOpen}
        >
          {t('workers.deployments')}
        </Button>
      </div>
      <Chips label={t('workers.domains')} items={project.domains} />
      <p className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
        {l ? (
          <>
            <span>{t('workers.latest')}</span>
            <When iso={l.created_at} />
            <span>{t(`workers.env.${l.env}`)}</span>
            <span className="font-mono">{l.branch}</span>
            <span className="font-mono">{shortId(l.commit)}</span>
            <DeployStatus status={l.status} />
          </>
        ) : (
          <span>{t('workers.noDeployments')}</span>
        )}
      </p>
    </li>
  )
}

// ref: b28a75691ae8
