import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CardSkeleton } from '@/components/ui/card-skeleton'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../hooks/useIsRoot'
import { ApiError } from '../../lib/apiError'
import type { FreezeWindow } from '../../queries/deployFreeze'
import {
  useGlobalDeployFreeze,
  useSetGlobalDeployFreeze,
} from '../../queries/globalDeployFreeze'
import { FreezeWindowFields } from '../DeployFreezeCard'
import { EMPTY_WINDOW } from '../deployFreezeWindow'

// Vacation windows are returned by the same GET but the PUT replaces only
// global ones, so sending them back would copy them.
const isVacation = (w: FreezeWindow) => w.scope === 'vacation'

function WindowList({ windows }: Readonly<{ windows: FreezeWindow[] }>) {
  const { t } = useTranslation('deployFreezes')
  return (
    <ul className="space-y-1">
      {windows.map((w) => (
        <li key={w.id} className="font-mono text-xs break-words">
          {t('global.summary', {
            cron: w.cron,
            duration: w.duration,
            zone: w.timezone || 'UTC',
          })}
          {w.reason ? ` · ${w.reason}` : ''}
        </li>
      ))}
    </ul>
  )
}

export function GlobalWindowsCard() {
  const { t } = useTranslation('deployFreezes')
  const isRoot = useIsRoot()
  const freeze = useGlobalDeployFreeze()
  const save = useSetGlobalDeployFreeze()
  const remove = useSetGlobalDeployFreeze()
  const [draft, setDraft] = useState<FreezeWindow[] | null>(null)

  if (freeze.isPending) return <CardSkeleton titleWidth="w-40" rows={2} />
  if (freeze.error instanceof ApiError && freeze.error.status === 501) {
    return null
  }

  const all = freeze.data?.windows ?? []
  const saved = all.filter((w) => !isVacation(w))
  const vacation = all.filter(isVacation)
  const windows = draft ?? saved

  const onSave = () => {
    save.mutate(windows, {
      onSuccess: () => {
        setDraft(null)
        toast.add({ title: t('global.saved'), type: 'success' })
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('global.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <p className="text-sm text-muted-foreground">{t('global.body')}</p>
        {freeze.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {freeze.error.message}
          </p>
        ) : (
          <>
            {windows.length === 0 ? (
              <p className="text-sm text-muted-foreground italic">
                {t('global.empty')}
              </p>
            ) : isRoot ? (
              <FreezeWindowFields
                idPrefix="global-freeze"
                windows={windows}
                onChange={setDraft}
                labels={{
                  cron: t('global.cron'),
                  duration: t('global.duration'),
                  timezone: t('timezone'),
                  reason: t('global.reason'),
                  remove: (n) => t('global.remove', { n }),
                }}
                renderRemove={(w, i) => {
                  const drop = () => setDraft(windows.filter((_, j) => j !== i))
                  const label = t('global.remove', { n: i + 1 })
                  const icon = <TrashGlassIcon className="size-5" />
                  if (!w.id) {
                    return (
                      <Button
                        variant="outline"
                        size="sm"
                        aria-label={label}
                        onClick={drop}
                      >
                        {icon}
                      </Button>
                    )
                  }
                  return (
                    <ConfirmAction
                      title={label}
                      consequences={[t('deleteConsequence')]}
                      confirmLabel={t('delete')}
                      pendingLabel={t('deleting')}
                      pending={remove.isPending}
                      error={remove.error?.message}
                      onOpenChange={() => remove.reset()}
                      onConfirm={(close) => {
                        remove.mutate(
                          saved.filter((s) => s.id !== w.id),
                          {
                            onSuccess: () => {
                              if (draft) drop()
                              close()
                            },
                          },
                        )
                      }}
                      trigger={(open) => (
                        <Button
                          variant="outline"
                          size="sm"
                          aria-label={label}
                          onClick={open}
                        >
                          {icon}
                        </Button>
                      )}
                    />
                  )
                }}
              />
            ) : (
              <WindowList windows={windows} />
            )}
            {vacation.length > 0 ? (
              <div className="text-sm text-muted-foreground">
                <p className="font-medium text-foreground">
                  {t('global.vacation')}
                </p>
                <WindowList windows={vacation} />
              </div>
            ) : null}
            {save.error ? (
              <p role="alert" className="text-sm text-destructive">
                {save.error.message}
              </p>
            ) : null}
            {isRoot ? (
              <div className="flex flex-wrap gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => setDraft([...windows, { ...EMPTY_WINDOW }])}
                >
                  <PlusGlassIcon className="size-5" data-icon="inline-start" />
                  {t('global.add')}
                </Button>
                <Button
                  size="sm"
                  onClick={onSave}
                  disabled={draft === null || save.isPending}
                >
                  {save.isPending ? t('saving') : t('save')}
                </Button>
                {draft !== null ? (
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      setDraft(null)
                      save.reset()
                    }}
                  >
                    {t('global.discard')}
                  </Button>
                ) : null}
              </div>
            ) : null}
          </>
        )}
      </CardContent>
    </Card>
  )
}

// ref: bb261d5a0716
