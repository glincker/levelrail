import { lazy, Suspense, useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LockGlassIcon, RotateCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { isStepUpRequired } from '../../queries/envProtection'
import {
  SECRET_REUSE_STEP_UP,
  useFindSecretReuse,
  type ReuseGroup,
} from '../../queries/secretReuse'
import { useReuseReason } from './reuseReason'

const StepUpDialog = lazy(() =>
  import('../env/StepUpDialog').then((m) => ({ default: m.StepUpDialog })),
)
const ShareReusedDialog = lazy(() => import('./ShareReusedDialog'))
const ReplaceReusedDialog = lazy(() => import('./ReplaceReusedDialog'))

/** SecretReuseCard finds one value pasted into several apps and turns it into one shared secret. */
export default function SecretReuseCard({ projectId }: { projectId: string }) {
  const { t } = useTranslation('secretReuse')
  const reason = useReuseReason()
  const find = useFindSecretReuse(projectId)
  const [fix, setFix] = useState<{
    group: ReuseGroup
    kind: 'share' | 'replace'
  } | null>(null)
  const [retry, setRetry] = useState<{ run: () => void } | null>(null)
  const { mutate: runFind } = find

  const askStepUp = useCallback((run: () => void) => {
    setRetry({ run })
  }, [])
  const check = useCallback(() => {
    const run = () => {
      runFind(undefined, {
        onError: (err) => {
          if (isStepUpRequired(err)) askStepUp(run)
        },
      })
    }
    run()
  }, [runFind, askStepUp])

  const groups = find.data?.groups
  const dialog = fix && {
    group: fix.group,
    project: projectId,
    onStepUp: askStepUp,
    onClose: (changed: boolean) => {
      setFix(null)
      if (changed) check()
    },
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center justify-between gap-2">
          <span className="flex items-center gap-2">
            <LockGlassIcon className="size-5" aria-hidden />
            {t('title')}
          </span>
          <Button
            variant="outline"
            size="sm"
            onClick={check}
            disabled={find.isPending}
          >
            <RotateCwGlassIcon size="1.4em" aria-hidden />
            {t('check')}
          </Button>
        </CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="empty:hidden">
        {find.error && !isStepUpRequired(find.error) ? (
          <p role="alert" className="text-sm text-destructive">
            {find.error.message}
          </p>
        ) : null}
        {groups?.length === 0 ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('none', { min: find.data?.min_length })}
          </p>
        ) : null}
        {groups && groups.length > 0 ? (
          <ul className="divide-y">
            {groups.map((g) => {
              const best = g.places.at(0)
              const apps = [...new Set(g.copies.map((c) => c.app))]
              return (
                <li
                  key={g.id}
                  className="flex flex-wrap items-center justify-between gap-2 py-2"
                >
                  <div className="min-w-0 flex-1 space-y-1 text-sm">
                    <p className="break-words">
                      {t('same', {
                        keys: g.keys.join(', '),
                        apps: apps.join(', '),
                      })}
                    </p>
                    {best?.blocked ? (
                      <p className="text-xs break-words text-muted-foreground">
                        {t('notShareable', {
                          reason: reason(best.blocked, best.blocked_by),
                        })}
                      </p>
                    ) : null}
                  </div>
                  <div className="flex flex-wrap gap-2">
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => {
                        setFix({ group: g, kind: 'replace' })
                      }}
                    >
                      {t('replace')}
                    </Button>
                    {best && !best.blocked ? (
                      <Button
                        size="sm"
                        onClick={() => {
                          setFix({ group: g, kind: 'share' })
                        }}
                      >
                        {t('share')}
                      </Button>
                    ) : null}
                  </div>
                </li>
              )
            })}
          </ul>
        ) : null}
        <Suspense fallback={null}>
          {dialog && fix?.kind === 'share' ? (
            <ShareReusedDialog {...dialog} />
          ) : null}
          {dialog && fix?.kind === 'replace' ? (
            <ReplaceReusedDialog {...dialog} />
          ) : null}
          {retry ? (
            <StepUpDialog
              scope={SECRET_REUSE_STEP_UP}
              description={t('stepUp')}
              onVerified={() => {
                const { run } = retry
                setRetry(null)
                run()
              }}
              onCancel={() => {
                setRetry(null)
              }}
            />
          ) : null}
        </Suspense>
      </CardContent>
    </Card>
  )
}

// ref: 311761f2f029
