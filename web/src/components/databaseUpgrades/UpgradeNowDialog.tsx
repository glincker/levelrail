import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ArrowUpGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { useUpgradeNow } from '../../queries/databaseUpgrades'
import type { UpgradeKind } from '../../types/databaseUpgrades'
import { UpgradeStepList } from './UpgradeStepList'
import { useLinkedApps } from '../databases/useLinkedApps'

// Silent when no app is linked: the step list already covers the outage.
function UpgradeLinkedApps({ name }: { name: string }) {
  const { t } = useTranslation('databaseUpgrades')
  const { apps, isError } = useLinkedApps(name)
  if (!isError && apps.length === 0) return null
  return (
    <p className="text-sm text-foreground">
      {isError
        ? t('dialog.linkedUnknown')
        : t('dialog.linkedApps', { apps: apps.join(', ') })}
    </p>
  )
}

/** UpgradeNowDialog starts a manual upgrade once the operator types the database name. */
export function UpgradeNowDialog({
  databaseName,
  version,
  kind,
  disabled,
}: {
  databaseName: string
  version: string
  kind?: UpgradeKind
  disabled?: boolean
}) {
  const { t } = useTranslation('databaseUpgrades')
  const [open, setOpen] = useState(false)
  const [typed, setTyped] = useState('')
  const upgrade = useUpgradeNow(databaseName)

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setTyped('')
      upgrade.reset()
    }
  }

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        disabled={disabled}
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <ArrowUpGlassIcon className="size-5" aria-hidden="true" />
        {t('targets.upgradeNow')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={t('dialog.title', { name: databaseName, version })}
        subtitle={t('dialog.description')}
        focusBody
      >
        <div className="grid gap-4">
          <UpgradeStepList databaseName={databaseName} kind={kind} />
          {open ? <UpgradeLinkedApps name={databaseName} /> : null}
          <Field>
            <FieldLabel htmlFor={`upgrade-confirm-${version}`}>
              {t('dialog.confirmLabel', { name: databaseName })}
            </FieldLabel>
            <Input
              id={`upgrade-confirm-${version}`}
              value={typed}
              autoComplete="off"
              onChange={(e) => {
                setTyped(e.target.value)
              }}
            />
          </Field>
          {upgrade.isError ? (
            <p className="text-sm text-destructive" role="alert">
              {upgrade.error.message}
            </p>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              {t('dialog.cancel')}
            </Button>
            <Button
              type="button"
              disabled={typed !== databaseName || upgrade.isPending}
              onClick={() => {
                upgrade.mutate(
                  { version, confirm: typed },
                  {
                    onSuccess: () => {
                      handleOpenChange(false)
                      toast.add({
                        title: t('dialog.toast', { version }),
                        type: 'success',
                      })
                    },
                    onError: (err) => {
                      toast.add({
                        title: t('dialog.failedToast'),
                        description: err.message,
                        type: 'error',
                      })
                    },
                  },
                )
              }}
            >
              {upgrade.isPending ? t('dialog.starting') : t('dialog.confirm')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
