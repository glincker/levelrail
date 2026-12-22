import { Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  DatabaseGlassIcon,
  GlobeGlassIcon,
  InfoGlassIcon,
  PackageGlassIcon,
  ScrollTextGlassIcon,
  ServerGlassIcon,
  ShieldGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { ModalShell } from '@/components/ui/modal-shell'
import { AppLogo } from '../apps/AppMetaChips'
import type { Problem, ProblemResource } from '../../lib/dashboardProblems'
import type { ActionSpec } from '../../lib/fleetSuggestions'
import { cn } from '@/lib/utils'
import { SnoozeButton } from './SnoozeButton'

const RESOURCE_ICON: Record<ProblemResource, typeof PackageGlassIcon> = {
  app: PackageGlassIcon,
  server: ServerGlassIcon,
  domain: GlobeGlassIcon,
  database: DatabaseGlassIcon,
  system: ShieldGlassIcon,
}

function ResourceMark({ problem, icon }: { problem: Problem; icon?: string }) {
  const { t } = useTranslation('dashboard')
  const danger = problem.tone === 'danger'
  const Severity = danger ? CircleAlertGlassIcon : TriangleAlertGlassIcon
  const Resource = RESOURCE_ICON[problem.resource]
  return (
    <span className="relative shrink-0">
      {problem.resource === 'app' ? (
        <Suspense fallback={<span className="block size-8" />}>
          <AppLogo image={problem.image ?? ''} icon={icon} />
        </Suspense>
      ) : (
        <span className="flex size-8 items-center justify-center rounded-lg bg-muted text-muted-foreground">
          <Resource aria-hidden="true" className="size-5" />
        </span>
      )}
      <span
        className={cn(
          'absolute -right-1 -bottom-1 flex rounded-full bg-card',
          danger ? 'text-tone-danger' : 'text-tone-warning',
        )}
      >
        <Severity aria-hidden="true" className="size-4" />
        <span className="sr-only">
          {t(danger ? 'problems.critical' : 'problems.warning')}
        </span>
      </span>
    </span>
  )
}

export function ProblemRow({
  problem,
  focused,
  app,
  onRun,
}: {
  problem: Problem
  focused: boolean
  app?: { image: string; icon?: string }
  onRun: (spec: ActionSpec) => void
}) {
  const { t } = useTranslation('dashboard')
  const [open, setOpen] = useState(false)
  const { headline, action, logs, askAi } = problem
  const title = t(`problems.headline.${headline.key}`, {
    name: headline.name,
    count: headline.count,
    port: headline.port,
  })
  const why = t(`problems.why.${problem.why}`)
  const label = action.label ?? t(`problems.action.${action.key}`)
  const marked = app ? { ...problem, image: app.image } : problem
  const run = () => {
    onRun(action.spec)
  }
  return (
    <li
      className={cn(
        '@container',
        focused ? 'rounded-xl bg-muted/50 p-3' : 'px-3 py-1',
      )}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <ResourceMark problem={marked} icon={app?.icon} />
        <span className="min-w-0 flex-1 basis-40">
          <span className="block text-sm font-medium break-words text-foreground">
            {title}
          </span>
          {focused ? (
            <span className="block text-sm text-muted-foreground">{why}</span>
          ) : null}
        </span>
        <span className="ml-auto flex shrink-0 items-center gap-1">
          <Button
            size="sm"
            variant={focused ? 'default' : 'outline'}
            className="whitespace-nowrap"
            aria-label={t('problems.actionFor', { action: label, title })}
            onClick={run}
          >
            {label}
          </Button>
          {logs ? (
            <Button
              size="icon-sm"
              variant="ghost"
              aria-label={t('problems.logs', { name: problem.name })}
              title={t('problems.logs', { name: problem.name })}
              onClick={() => {
                onRun(logs)
              }}
            >
              <ScrollTextGlassIcon size="1.4em" />
            </Button>
          ) : null}
          {problem.tone !== 'danger' ? (
            <SnoozeButton ids={problem.ids} />
          ) : null}
          <Button
            size="icon-sm"
            variant="ghost"
            aria-haspopup="dialog"
            aria-label={t('problems.details', { title })}
            title={t('problems.details', { title })}
            onClick={() => {
              setOpen(true)
            }}
          >
            <InfoGlassIcon size="1.4em" />
          </Button>
        </span>
      </div>
      {open ? (
        <ModalShell
          open
          onOpenChange={setOpen}
          size="md"
          title={title}
          subtitle={why}
          footer={
            <>
              {askAi ? (
                <Button
                  variant="outline"
                  onClick={() => {
                    onRun(askAi)
                  }}
                >
                  {t('needsAttention.askAi')}
                </Button>
              ) : null}
              <Button
                onClick={() => {
                  setOpen(false)
                  run()
                }}
              >
                {label}
              </Button>
            </>
          }
        >
          <CodeBlock
            code={problem.raw}
            title={t('problems.output')}
            label={t('problems.output')}
            wrap
          />
        </ModalShell>
      ) : null}
    </li>
  )
}

// ref: c7420bff073d
