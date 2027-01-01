import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { LoaderCircleGlassIcon } from '@thesvg/ui-react'
import { SpinIcon } from '@/components/ui/levelrail-loader'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { useDeploymentsStream } from '../../hooks/useDeploymentsStream'
import { EMPTY_FILTERS } from '../../lib/deploymentFilters'
import { durationLabel, statusView } from '../../lib/deploymentPresentation'
import { deploymentsLaneOptions } from '../../queries/deployments'
import type { Deployment } from '../../types/deployment'

// Matches no list query, so the stream only patches the lane and replaces rows.
const NO_LIST_KEY = ['deployments', 'header'] as const
const notAtTop = () => false
// Polled rather than streamed: HTTP/1.1 caps connections per host.
const POLL_MS =
  (Number(import.meta.env.VITE_DEPLOYING_NOW_POLL_SECONDS) || 15) * 1000

function DeployingRows({
  rows,
  onOpen,
}: Readonly<{ rows: Deployment[]; onOpen: () => void }>) {
  // Mounted only while the popover is open, so the stream closes with it.
  useDeploymentsStream(EMPTY_FILTERS, NO_LIST_KEY, notAtTop)
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = setInterval(() => {
      setNow(Date.now())
    }, 1000)
    return () => {
      clearInterval(id)
    }
  }, [])
  return (
    <ul className="flex max-h-80 flex-col overflow-y-auto">
      {rows.map((d) => {
        const step =
          d.steps?.items?.find((s) => s.state === 'running')?.name ??
          statusView(d.status).label
        return (
          <li key={d.id}>
            <Link
              to="/deployments"
              search={{ d: d.id }}
              onClick={onOpen}
              className="flex min-w-0 items-center gap-3 rounded-lg px-2 py-2 outline-hidden hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring"
            >
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm font-medium">
                  <ClipReveal text={d.app} />
                  {d.app}
                </span>
                <span className="block truncate text-xs text-muted-foreground">
                  <ClipReveal text={step} />
                  {step}
                </span>
              </span>
              <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
                {durationLabel(d, now)}
              </span>
            </Link>
          </li>
        )
      })}
    </ul>
  )
}

/** Header entry for running and queued deploys, hidden when there are none. */
export function DeployingNowButton() {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const { data: rows = [] } = useQuery({
    ...deploymentsLaneOptions(),
    refetchInterval: POLL_MS,
  })
  if (open && rows.length === 0) setOpen(false)
  if (rows.length === 0) return null
  const label = t('shell.deploying.label', { count: rows.length })

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="gap-1.5 rounded-full px-2.5 @max-md:min-h-10"
            aria-label={label}
            title={label}
          />
        }
      >
        <SpinIcon
          icon={LoaderCircleGlassIcon}
          aria-hidden="true"
          className="size-4 lr-spin"
        />
        <span className="tabular-nums">{rows.length}</span>
      </PopoverTrigger>
      <PopoverContent
        align="end"
        className="w-80 max-w-[calc(100vw-1rem)]"
        glass
      >
        <PopoverHeader>
          <PopoverTitle>{t('shell.deploying.title')}</PopoverTitle>
          <p className="text-xs text-muted-foreground">
            {t('shell.deploying.scope')}
          </p>
        </PopoverHeader>
        <DeployingRows
          rows={rows}
          onOpen={() => {
            setOpen(false)
          }}
        />
      </PopoverContent>
    </Popover>
  )
}

// ref: 05f996169cc4
