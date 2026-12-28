import { createFileRoute, Link } from '@tanstack/react-router'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { lazy, Suspense } from 'react'
import { ArrowLeftRightGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import {
  environmentListQueryOptions,
  useEnvironments,
} from '../../../../queries/environments'
import {
  environmentCompareQueryOptions,
  useEnvironmentCompare,
} from '../../../../queries/environmentCompare'
import { EnvironmentEnvCompareView } from '../../../../components/EnvironmentEnvCompareView'
import { EnvironmentServiceDrift } from '../../../../components/EnvironmentServiceDrift'
import { Breadcrumbs } from '../../../../components/Breadcrumbs'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { EmptyState } from '@/components/ui/empty-state'
import { PageTemplate } from '@/components/shell/PageTemplate'

const SettingsDiffCard = lazy(() =>
  import('../../../../components/environments/SettingsDiffCard').then((m) => ({
    default: m.SettingsDiffCard,
  })),
)

interface EnvironmentCompareSearch {
  a?: string
  b?: string
}

// A plain function, not a zod schema: matches
// routes/apps/$name/deploys/compare.tsx's own reasoning for the same
// shape of search params (two optional strings, no reason to pull zod
// in just for this).
function validateEnvironmentCompareSearch(
  search: Record<string, unknown>,
): EnvironmentCompareSearch {
  const { a, b } = search
  return {
    a: typeof a === 'string' && a !== '' ? a : undefined,
    b: typeof b === 'string' && b !== '' ? b : undefined,
  }
}

// Reached from ProjectEnvironmentsPanel's "Compare" action (or directly
// via a/b search params): pick two of a project's environments and see
// which env var keys drift between their resolved effective sets. See
// internal/api/environment_compare.go's own doc comment for the
// endpoint this loads and exactly what "effective" means here.
export const Route = createFileRoute('/projects/$id/environments/compare')({
  validateSearch: validateEnvironmentCompareSearch,
  loaderDeps: ({ search }) => ({ a: search.a, b: search.b }),
  loader: ({ context: { queryClient }, params: { id }, deps: { a, b } }) => {
    const tasks: Promise<unknown>[] = [
      queryClient.ensureQueryData(environmentListQueryOptions(id)),
    ]
    if (a && b) {
      tasks.push(
        queryClient.ensureQueryData(environmentCompareQueryOptions(id, a, b)),
      )
    }
    return Promise.all(tasks)
  },
  component: EnvironmentComparePage,
  pendingComponent: EnvironmentComparePagePending,
})

function EnvironmentComparePage() {
  const { id } = Route.useParams()
  const { a, b } = Route.useSearch()
  const navigate = Route.useNavigate()
  const { data: environments } = useEnvironments(id)
  const { t } = useTranslation('environments')

  return (
    <PageTemplate
      breadcrumb={<Breadcrumbs projectId={id} />}
      title={
        <span className="flex items-center gap-2">
          <ArrowLeftRightGlassIcon className="size-5 text-muted-foreground" />
          {t('compare.title')}
        </span>
      }
    >
      {environments.length < 2 ? (
        <EmptyState
          icon={<ArrowLeftRightGlassIcon className="size-6" />}
          title={t('compare.needTwoTitle')}
          description={t('compare.needTwoHint')}
          action={
            <Link
              to="/projects/$id"
              params={{ id }}
              className={cn(buttonVariants({ size: 'sm' }))}
            >
              {t('compare.needTwoAction')}
            </Link>
          }
        />
      ) : null}

      <Card className={environments.length < 2 ? 'hidden' : undefined}>
        <CardHeader>
          <CardTitle>{t('compare.pickTitle')}</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-wrap items-end gap-3">
          <EnvironmentPicker
            label={t('compare.labelA')}
            environments={environments}
            value={a}
            onChange={(value) => {
              void navigate({ search: (prev) => ({ ...prev, a: value }) })
            }}
          />
          <Button
            type="button"
            variant="outline"
            size="icon"
            aria-label={t('compare.swap')}
            title={t('compare.swap')}
            disabled={!a || !b || a === b}
            onClick={() => {
              void navigate({ search: (prev) => ({ ...prev, a: b, b: a }) })
            }}
          >
            <ArrowLeftRightGlassIcon className="size-4" aria-hidden="true" />
          </Button>
          <EnvironmentPicker
            label={t('compare.labelB')}
            environments={environments}
            value={b}
            onChange={(value) => {
              void navigate({ search: (prev) => ({ ...prev, b: value }) })
            }}
          />
        </CardContent>
      </Card>

      {environments.length < 2 ? null : !a || !b ? (
        <EmptyState
          icon={<ArrowLeftRightGlassIcon className="size-6" />}
          title={t('compare.pickTitle')}
          description={t('compare.pickHint')}
        />
      ) : a === b ? (
        <EmptyState
          icon={<ArrowLeftRightGlassIcon className="size-6" />}
          title={t('compare.sameTitle')}
          description={t('compare.sameHint')}
        />
      ) : (
        <EnvironmentCompareLoaded projectId={id} a={a} b={b} />
      )}
    </PageTemplate>
  )
}

function EnvironmentPicker({
  label,
  environments,
  value,
  onChange,
}: {
  label: string
  environments: { id: string; name: string }[]
  value: string | undefined
  onChange: (value: string) => void
}) {
  const { t } = useTranslation('environments')
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-[13px] font-medium text-muted-foreground">
        {label}
      </span>
      <Select
        value={value ?? ''}
        onValueChange={(next) => {
          if (next) {
            onChange(next)
          }
        }}
      >
        <SelectTrigger className="w-48" aria-label={label}>
          <SelectValue placeholder={t('compare.selectPlaceholder')} />
        </SelectTrigger>
        <SelectContent>
          {environments.map((env) => (
            <SelectItem key={env.id} value={env.id}>
              {env.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}

function EnvironmentCompareLoaded({
  projectId,
  a,
  b,
}: {
  projectId: string
  a: string
  b: string
}) {
  const { data: compare } = useEnvironmentCompare(projectId, a, b)
  return (
    <div className="space-y-4">
      <EnvironmentServiceDrift
        projectId={projectId}
        a={compare.a.environment}
        b={compare.b.environment}
      />
      <EnvironmentEnvCompareView
        key={`${a}:${b}`}
        compare={compare}
        projectId={projectId}
      />
      <Suspense fallback={<Skeleton className="h-24 w-full" />}>
        <SettingsDiffCard projectId={projectId} a={a} b={b} />
      </Suspense>
    </div>
  )
}

function EnvironmentComparePagePending() {
  return (
    <div className="space-y-6">
      <div className="h-6 w-48 animate-pulse motion-reduce:animate-none rounded bg-muted" />
      <Card>
        <CardContent className="space-y-3 pt-6" aria-hidden="true">
          <Skeleton className="h-9 w-full" />
          <Skeleton className="h-24 w-full" />
        </CardContent>
      </Card>
    </div>
  )
}
