import { copyText } from '@/lib/clipboard'
import { useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { Link, useParams, useRouter } from '@tanstack/react-router'
import type { ErrorComponentProps } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CircleAlertGlassIcon,
  CopyGlassIcon,
  HouseGlassIcon,
  PlugGlassIcon,
  RotateCwGlassIcon,
  SocialGithubGlassIcon,
} from '@thesvg/ui-react'
import { ApiError, isDemoFinalError, routeErrorMessage } from '@/lib/apiError'
import { DemoInstallState } from '@/components/demo/DemoInstallState'
import { isConnectivityError } from '@/lib/connectionState'
import { BrandContext } from '@/lib/brandContext'
import { appListQueryOptions } from '@/queries/apps'
import { databaseListQueryOptions } from '@/queries/databases'
import { LazyReportIssueDialog } from './LazyReportIssueDialog'
import { ForbiddenState } from './teams/ForbiddenState'
import { NotFoundState, type NotFoundResource } from './NotFoundState'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { errorReport } from '@/lib/errorReport'
import { updatesQueryOptions } from '@/queries/updates'
import { Summary } from '@/components/ui/summary'

const DEFAULT_SUPPORT_URL = 'https://github.com/glincker/levelrail/issues'

function CopyDetailsButton({ error }: { error: unknown }) {
  const { t } = useTranslation('common')
  const [copied, setCopied] = useState(false)
  const updates = useQuery({ ...updatesQueryOptions(), retry: false })
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      onClick={() => {
        void copyText(
          errorReport(
            error,
            t('routeError.detailsHeader'),
            updates.data?.current_version,
          ),
          () => {
            setCopied(true)
          },
        )
      }}
    >
      {copied ? (
        <CheckGlassIcon size="1.4em" aria-hidden="true" />
      ) : (
        <CopyGlassIcon size="1.4em" aria-hidden="true" />
      )}
      {copied ? t('routeError.copied') : t('routeError.copy')}
    </Button>
  )
}

function ReportLink({ error }: { error: unknown }) {
  const { t } = useTranslation('common')
  const brand = useContext(BrandContext)
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        <SocialGithubGlassIcon size="1.4em" aria-hidden="true" />
        {t('routeError.report')}
      </Button>
      <LazyReportIssueDialog
        open={open}
        onOpenChange={setOpen}
        source="error"
        supportUrl={brand?.SupportURL || DEFAULT_SUPPORT_URL}
        errorMessage={routeErrorMessage(error)}
        requestId={error instanceof ApiError ? error.requestId : undefined}
      />
    </>
  )
}

function RetryButton({ label, reset }: { label: string; reset: () => void }) {
  const router = useRouter()
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      onClick={() => {
        // Reset alone re-renders the failed match; invalidate re-runs the loaders.
        void router.invalidate()
        reset()
      }}
    >
      <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
      {label}
    </Button>
  )
}

function ErrorCard({
  icon,
  title,
  children,
}: {
  icon: ReactNode
  title: string
  children: ReactNode
}) {
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    heading.current?.focus()
  }, [])
  return (
    <div
      role="alert"
      className="flex min-h-[40vh] items-center justify-center p-4"
    >
      <Card className="w-full max-w-md">
        <CardHeader>
          <div className="flex items-center gap-2">
            {icon}
            <h2
              ref={heading}
              tabIndex={-1}
              className="font-heading text-base font-medium leading-snug outline-none"
            >
              {title}
            </h2>
          </div>
        </CardHeader>
        <CardContent className="space-y-4">{children}</CardContent>
      </Card>
    </div>
  )
}

function RequestId({ error }: { error: unknown }) {
  const { t } = useTranslation('common')
  if (!(error instanceof ApiError) || !error.requestId) return null
  return (
    <p className="font-mono text-xs text-muted-foreground">
      {t('routeError.requestId', { id: error.requestId })}
    </p>
  )
}

// A TypeError from fetch itself means no response; any other TypeError is a bug.
const FETCH_FAILURE =
  /failed to fetch|networkerror|load failed|network request failed/i

function isUnreachable(error: unknown): boolean {
  if (error instanceof ApiError) {
    return isConnectivityError(error) || error.status >= 500
  }
  return error instanceof TypeError && FETCH_FAILURE.test(error.message)
}

const CHUNK_FAILURE =
  /dynamically imported module|importing a module script failed|unable to preload/i

// lib/staleChunk.ts sets this key when it reloads, and only if the server answered.
function reloadDidNotHelp(error: unknown): boolean {
  if (!(error instanceof Error) || !CHUNK_FAILURE.test(error.message)) {
    return false
  }
  try {
    return sessionStorage.getItem('stale-chunk-reload') !== null
  } catch {
    return false
  }
}

// Reads names the user already has cached; never blocks the error view.
function useCandidates(resource: NotFoundResource): string[] {
  const apps = useQuery({
    ...appListQueryOptions(),
    enabled: resource === 'app',
    retry: false,
  })
  const dbs = useQuery({
    ...databaseListQueryOptions(),
    enabled: resource === 'database',
    retry: false,
  })
  if (resource === 'app') return (apps.data ?? []).map((a) => a.name)
  if (resource === 'database') return (dbs.data ?? []).map((d) => d.name)
  return []
}

const PARAM_FOR: Record<NotFoundResource, string> = {
  app: 'name',
  database: 'name',
  domain: 'domain',
  template: 'id',
  project: 'id',
  generic: '',
}

/** 404 view for a route whose URL param names the missing resource. */
export function ResourceNotFound({ resource }: { resource: NotFoundResource }) {
  const params: Record<string, string | undefined> = useParams({
    strict: false,
  })
  const key = PARAM_FOR[resource]
  const candidates = useCandidates(resource)
  return (
    <NotFoundState
      resource={resource}
      name={key ? params[key] : undefined}
      candidates={candidates}
    />
  )
}

// Router-level defaultErrorComponent (see main.tsx): classifies the error so
// a missing page, an unreachable server and a bug each get the right view.
export function RouteErrorFallback({
  error,
  reset,
  resource = 'generic',
}: ErrorComponentProps & { resource?: NotFoundResource }) {
  const { t } = useTranslation('common')
  if (isDemoFinalError(error)) return <DemoInstallState />
  if (error instanceof ApiError && error.status === 403) {
    return <ForbiddenState message={error.message} />
  }
  if (error instanceof ApiError && error.status === 404) {
    return <ResourceNotFound resource={resource} />
  }
  if (reloadDidNotHelp(error)) {
    return (
      <ErrorCard
        icon={
          <RotateCwGlassIcon
            className="size-6 text-destructive"
            aria-hidden="true"
          />
        }
        title={t('routeError.updated.title')}
      >
        <p className="text-sm text-muted-foreground">
          {t('routeError.updated.body')}
        </p>
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => {
              window.location.reload()
            }}
          >
            {t('routeError.updated.reload')}
          </Button>
          <CopyDetailsButton error={error} />
        </div>
      </ErrorCard>
    )
  }
  if (isUnreachable(error)) {
    return (
      <ErrorCard
        icon={
          <PlugGlassIcon
            className="size-6 text-destructive"
            aria-hidden="true"
          />
        }
        title={t('routeError.unreachable.title')}
      >
        <p className="text-sm text-muted-foreground">
          {t('routeError.unreachable.body')}
        </p>
        <RequestId error={error} />
        <div className="flex flex-wrap gap-2">
          <RetryButton
            label={t('routeError.unreachable.retry')}
            reset={reset}
          />
          <CopyDetailsButton error={error} />
        </div>
      </ErrorCard>
    )
  }
  return (
    <ErrorCard
      icon={
        <CircleAlertGlassIcon
          className="size-6 text-destructive"
          aria-hidden="true"
        />
      }
      title={t('routeError.generic.title')}
    >
      <p className="text-sm text-muted-foreground">
        {t('routeError.generic.body')}
      </p>
      <details className="text-sm">
        <Summary className="text-muted-foreground">
          {t('routeError.details')}
        </Summary>
        <p className="mt-2 break-words font-mono text-xs text-foreground">
          {routeErrorMessage(error)}
        </p>
        <RequestId error={error} />
      </details>
      <div className="flex flex-wrap gap-2">
        <RetryButton label={t('routeError.generic.retry')} reset={reset} />
        <Link to="/">
          <Button type="button" variant="ghost" size="sm">
            <HouseGlassIcon size="1.4em" aria-hidden="true" />
            {t('routeError.generic.home')}
          </Button>
        </Link>
        <CopyDetailsButton error={error} />
        <ReportLink error={error} />
      </div>
    </ErrorCard>
  )
}
