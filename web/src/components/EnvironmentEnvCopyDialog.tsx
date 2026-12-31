import { useEffect, useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import {
  useCopyEnvironmentEnv,
  type EnvCopyAction,
  type EnvCopyResponse,
} from '../queries/environmentEnvCopy'
import { fetchSharedEnvUsage } from '../queries/sharedEnvUsage'
import { useSharedEnvRestartOffers } from './env/useSharedEnvRestartOffers'

const ACTION_VARIANT: Record<EnvCopyAction, 'success' | 'warning' | 'outline'> =
  { add: 'success', overwrite: 'warning', skip: 'outline', declared: 'success' }

// Shows the dry run for the chosen keys first, then copies on confirm.
export function EnvironmentEnvCopyDialog({
  open,
  onOpenChange,
  projectId,
  compareA,
  compareB,
  from,
  to,
  fromName,
  toName,
  keys,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  projectId: string
  compareA: string
  compareB: string
  from: string
  to: string
  fromName: string
  toName: string
  keys: string[]
}) {
  const t = useUntypedNamespaceT('environments')
  const [overwrite, setOverwrite] = useState(false)
  const [plan, setPlan] = useState<EnvCopyResponse | null>(null)
  const [done, setDone] = useState<EnvCopyResponse | null>(null)
  const copy = useCopyEnvironmentEnv(projectId, compareA, compareB)
  const { mutate: dryRun } = copy
  const [reading, setReading] = useState(false)
  const { offerRestart, offers } = useSharedEnvRestartOffers('environment', to)
  // Callers pass a fresh array each render; the joined string is the stable dependency.
  const keysKey = keys.join('\n')

  useEffect(() => {
    dryRun(
      {
        toId: to,
        req: {
          from_environment_id: from,
          keys: keysKey.split('\n'),
          overwrite,
          dry_run: true,
        },
      },
      {
        onSuccess: setPlan,
      },
    )
  }, [overwrite, from, to, keysKey, dryRun])

  const applicable = plan?.results.filter((r) => r.action !== 'skip') ?? []

  async function apply() {
    setReading(true)
    // Read before the copy; if it fails the restart offer says so.
    const usageBefore = await fetchSharedEnvUsage('environment', to).catch(
      () => undefined,
    )
    setReading(false)
    copy.mutate(
      {
        toId: to,
        req: {
          from_environment_id: from,
          keys,
          overwrite,
          dry_run: false,
        },
      },
      {
        onSuccess: (result) => {
          setDone(result)
          // A declared key has no value yet, so no app is behind on it.
          const changed = result.results
            .filter((r) => r.action === 'add' || r.action === 'overwrite')
            .map((r) => r.key)
          void offerRestart({ changed, removed: [] }, usageBefore)
        },
      },
    )
  }

  return (
    <ModalShell open={open} onOpenChange={onOpenChange} size="md" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('compare.copyDialog.title', { from: fromName, to: toName })}
          </DialogTitle>
          <DialogDescription>
            {t('compare.copyDialog.description')}
          </DialogDescription>
        </ModalHeader>

        {done ? (
          <div className="space-y-2">
            <p role="status" className="text-sm">
              {t('compare.copyDialog.done', {
                count: done.results.filter((r) => r.action !== 'skip').length,
                name: toName,
              })}
            </p>
            {offers}
          </div>
        ) : (
          <div className="space-y-3">
            {copy.isError ? (
              <p role="alert" className="text-sm text-destructive">
                {copy.error.message}
              </p>
            ) : null}
            {plan === null && !copy.isError ? (
              <p className="text-sm text-muted-foreground">
                {t('compare.copyDialog.loading')}
              </p>
            ) : null}
            {plan ? (
              <ul className="max-h-60 space-y-1 overflow-auto text-sm">
                {plan.results.map((r) => (
                  <li key={r.key} className="flex flex-wrap items-center gap-2">
                    <span className="font-mono text-xs">{r.key}</span>
                    <Badge variant={ACTION_VARIANT[r.action]}>
                      {t(`compare.copyDialog.action.${r.action}`)}
                    </Badge>
                    {r.secret ? (
                      <span className="text-xs text-muted-foreground">
                        {t('compare.copyDialog.secretKept')}
                      </span>
                    ) : null}
                  </li>
                ))}
              </ul>
            ) : null}
            <div className="flex items-center gap-2">
              <Checkbox
                id="copy-overwrite"
                checked={overwrite}
                onCheckedChange={(v) => {
                  setOverwrite(v === true)
                }}
              />
              <Label htmlFor="copy-overwrite" className="text-sm">
                {t('compare.copyDialog.overwrite')}
              </Label>
            </div>
          </div>
        )}

        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              onOpenChange(false)
            }}
          >
            {done
              ? t('compare.copyDialog.close')
              : t('compare.copyDialog.cancel')}
          </Button>
          {done ? null : (
            <Button
              type="button"
              disabled={applicable.length === 0 || copy.isPending || reading}
              onClick={() => void apply()}
            >
              {t('compare.copyDialog.apply', { count: applicable.length })}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: e0b21051757f
