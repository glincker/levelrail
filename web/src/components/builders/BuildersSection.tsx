import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  HammerGlassIcon,
  PlusGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardAction,
  CardContent,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { InfoTip } from '../kit/InfoTip'
import { useBuilders } from '../../queries/builders'
import { useBuildRunners, type BuildRunner } from '../../queries/buildRunners'
import { formatAge } from '../../lib/format'
import { AddBuilderButton } from './AddBuilderButton'
import { BuilderCard } from './BuilderCard'
import { BuildersGallery } from './BuildersGallery'
import { TruncatedText } from '@/components/ui/TruncatedText'

// The dialog chunk loads on first open so the nodes page stays light.
const AddBuilderDialog = lazy(() => import('./AddBuilderDialog'))

// Remote builders come from the builder read model; this server from the runner list.
export function BuildersSection({
  addOpen,
  onAddOpenChange,
}: Readonly<{
  addOpen?: boolean
  onAddOpenChange?: (open: boolean) => void
}> = {}) {
  const { t } = useTranslation('nodes')
  const { t: tc } = useTranslation('common')
  const { data, isPending, isError, isFetching, refetch } = useBuilders()
  const builders = data?.builders ?? []
  const [innerOpen, setInnerOpen] = useState(false)
  const [loaded, setLoaded] = useState(false)
  const open = addOpen ?? innerOpen
  const setOpen = (next: boolean) => {
    if (next) setLoaded(true)
    setInnerOpen(next)
    onAddOpenChange?.(next)
  }

  const local = useBuildRunners().data?.runners?.find(
    (r) => r.kind === 'control_plane',
  )
  const count = builders.length + (local ? 1 : 0)

  return (
    <Card className="@container">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <HammerGlassIcon aria-hidden="true" className="size-4" />
          <h2 id="builders-title">{t('builders.title')}</h2>
          <Badge
            variant="muted"
            aria-label={t('builders.countLabel', { count })}
          >
            {count}
          </Badge>
          <InfoTip label={t('builders.tipLabel')}>
            <span className="block">{t('builders.tip')}</span>
            <span className="mt-1 block">{t('builders.add.explainer')}</span>
          </InfoTip>
        </CardTitle>
        {/* The empty state carries its own call to action, so one primary stays. */}
        {builders.length > 0 || isError ? (
          <CardAction>
            <AddBuilderButton onOpen={() => setOpen(true)} />
          </CardAction>
        ) : null}
      </CardHeader>
      <CardContent className="flex flex-1 flex-col gap-3">
        {local ? <LocalBuilderRow runner={local} /> : null}
        {isError && builders.length === 0 ? (
          <div className="flex items-center gap-3 rounded-lg bg-muted/30 px-4 py-3 text-sm text-muted-foreground">
            <TruncatedText
              as="span"
              text={t('builders.loadFailed')}
              className="min-w-0 flex-1 truncate"
            />
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={isFetching}
              onClick={() => void refetch()}
            >
              {tc('actions.retry')}
            </Button>
          </div>
        ) : builders.length > 0 ? (
          <BuildersGallery
            builders={builders}
            onAdd={() => setOpen(true)}
            renderCard={(b) => <BuilderCard key={b.id} builder={b} />}
          />
        ) : (
          <button
            type="button"
            aria-haspopup="dialog"
            disabled={isPending}
            onClick={() => setOpen(true)}
            className="flex w-full items-center gap-3 rounded-lg border border-dashed border-border px-4 py-3 text-left outline-none hover:bg-muted/40 focus-visible:ring-2 focus-visible:ring-state-accent motion-reduce:transition-none"
          >
            <PlusGlassIcon size="1.4em" aria-hidden="true" />
            <span className="min-w-0">
              <span className="block text-sm font-medium text-foreground">
                {t('builders.addMachine')}
              </span>
              <span className="block text-xs text-muted-foreground">
                {t('builders.addMachineHint')}
              </span>
            </span>
          </button>
        )}
      </CardContent>
      {loaded || open ? (
        <Suspense fallback={null}>
          <AddBuilderDialog open={open} onOpenChange={setOpen} />
        </Suspense>
      ) : null}
    </Card>
  )
}

function LocalBuilderRow({ runner }: Readonly<{ runner: BuildRunner }>) {
  const { t } = useTranslation('nodes')
  const facts = [
    runner.cpu_cores
      ? t('builders.local.cores', { count: runner.cpu_cores })
      : null,
    runner.architecture,
    runner.last_build_at
      ? t('builders.local.lastBuild', {
          when: formatAge(runner.last_build_at, ''),
          app: runner.last_build_app ?? '',
        })
      : t('builders.local.noBuild'),
  ].filter(Boolean)
  return (
    <div className="flex items-center gap-3 rounded-lg bg-muted/30 px-4 py-3">
      <ServerGlassIcon size="1.4em" aria-hidden="true" />
      <span className="min-w-0 flex-1">
        <span className="block text-sm font-medium text-foreground">
          {t('row.thisServer')}
        </span>
        <span className="block text-xs text-muted-foreground">
          {facts.join(' \u00b7 ')}
        </span>
      </span>
      <Badge variant={runner.status === 'offline' ? 'warning' : 'success'}>
        {t(`builders.local.status.${runner.status}`)}
      </Badge>
    </div>
  )
}
