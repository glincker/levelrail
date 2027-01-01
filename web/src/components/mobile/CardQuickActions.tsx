import { copyText } from '@/lib/clipboard'
import { useTranslation } from 'react-i18next'
import {
  CopyGlassIcon,
  RotateCcwGlassIcon,
  RotateCwGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { toast } from '@/components/ui/toast'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { useRestartApp } from '@/queries/apps'
import { useRollbackToDeploy } from '@/queries/deployControl'
import { useRollbackTargets } from '@/queries/deployGate'
import { useDomainUrl } from '../overview/useAppUrl'
import { RollbackUnavailable } from '../RollbackUnavailable'

const ROW =
  'flex min-h-11 w-full items-center gap-3 rounded-lg px-3 py-2 text-left text-sm text-foreground outline-hidden hover:bg-foreground/[0.06] focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50 [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground'

interface Props {
  app: string
  // Public hostname of a domain routed to this app, when the map knows one.
  host?: string
  open: boolean
  onOpenChange: (open: boolean) => void
  onLogs: () => void
}

// Long press on a card (touch) or "Quick actions" in the card menu (keyboard):
// the same four actions, reusing the app mutations and their confirm dialogs.
export function CardQuickActions({
  app,
  host,
  open,
  onOpenChange,
  onLogs,
}: Props) {
  const { t } = useTranslation(['infraCanvas', 'deploySafety'])
  const restart = useRestartApp()
  const toUrl = useDomainUrl()
  const rollback = useRollbackToDeploy(app)
  const targetsQuery = useRollbackTargets(app)
  const targets = targetsQuery.data
  const targetsFailed = targetsQuery.isError && !targets
  const target = targets?.find((x) => !x.live)

  const copy = () => {
    if (!host) return
    void copyText(
      toUrl(host),
      () => {
        onOpenChange(false)
      },
      { title: t('quick.copied') },
    )
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="bottom" showCloseButton={false} sizeKey="quick">
        <SheetHeader>
          <SheetTitle>{t('quick.title', { name: app })}</SheetTitle>
          <SheetDescription className="sr-only">
            {t('quick.description')}
          </SheetDescription>
        </SheetHeader>
        <div
          role="group"
          aria-label={t('quick.title', { name: app })}
          className="flex flex-col gap-1 px-2 pb-3"
        >
          <button
            type="button"
            className={ROW}
            onClick={() => {
              onOpenChange(false)
              onLogs()
            }}
          >
            <TerminalGlassIcon aria-hidden="true" />
            {t('quick.logs')}
          </button>
          <ConfirmAction
            trigger={(openDialog) => (
              <button
                type="button"
                className={ROW}
                disabled={restart.isPending}
                onClick={openDialog}
              >
                <RotateCwGlassIcon aria-hidden="true" />
                {t('quick.restart')}
              </button>
            )}
            title={t('quick.restartTitle', { name: app })}
            description={t('quick.restartDescription')}
            consequences={[t('quick.restartConsequence')]}
            confirmLabel={t('quick.restart')}
            pendingLabel={t('quick.restartPending')}
            pending={restart.isPending}
            error={restart.error?.message ?? null}
            onConfirm={(close) =>
              restart.mutate(app, {
                onSuccess: () => {
                  toast.add({
                    title: t('menu.restarted', { name: app }),
                    type: 'success',
                  })
                  close()
                  onOpenChange(false)
                },
              })
            }
          />
          <ConfirmAction
            trigger={(openDialog) => (
              <button
                type="button"
                className={ROW}
                disabled={!target}
                onClick={openDialog}
              >
                <RotateCcwGlassIcon aria-hidden="true" />
                {target || targetsFailed
                  ? t('quick.rollback')
                  : t('quick.noRollback')}
              </button>
            )}
            title={t('deploySafety:watch.rollbackTitle')}
            description={t('deploySafety:watch.rollbackDescription')}
            consequences={[
              t('deploySafety:watch.rollbackConsequence', {
                ref: target?.image ?? '',
              }),
            ]}
            confirmLabel={t('deploySafety:watch.rollbackConfirm')}
            pendingLabel={t('deploySafety:watch.rollbackPending')}
            pending={rollback.isPending}
            error={rollback.error?.message ?? null}
            onConfirm={(close) => {
              if (!target) return
              rollback.mutate(
                { deployId: target.deploy_id, confirm: false },
                {
                  onSuccess: () => {
                    toast.add({
                      title: t('deploySafety:watch.rollbackToast'),
                      type: 'success',
                    })
                    close()
                    onOpenChange(false)
                  },
                },
              )
            }}
          />
          {targetsFailed ? (
            <RollbackUnavailable
              className="px-3"
              onRetry={() => void targetsQuery.refetch()}
            />
          ) : null}
          {host ? (
            <button type="button" className={ROW} onClick={copy}>
              <CopyGlassIcon aria-hidden="true" />
              {t('quick.copyUrl')}
            </button>
          ) : null}
        </div>
      </SheetContent>
    </Sheet>
  )
}

// ref: f480b1d25ec3
