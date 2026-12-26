import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  backupTargetListQueryOptions,
  useTestBackupTarget,
} from '../../queries/backupTargets'
import { backupCoverageQueryOptions } from '../../queries/backupCoverage'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import { ProtectAllDialog } from '../backups/ProtectAllDialog'
import type { BackupTarget } from '../../types/backupTarget'
import { BrandTile } from '../BrandLogoBadge'
import { TargetSetupForm, type TargetPart } from '../backups/TargetSetupForm'
import { presetBrand, presetForEndpoint } from '../backups/targetPresets'
import { ConnectedRow, MiniWizard } from './MiniWizard'

const STAGES = ['provider', 'place', 'keys', 'done'] as const
const SHOWN = 4

function brandOf(target: BackupTarget): string {
  if (target.provider === 'aws') return presetBrand('aws')
  if (target.provider === 'r2') return presetBrand('r2')
  const preset = presetForEndpoint(target.endpoint ?? '')
  return preset ? presetBrand(preset) : ''
}

function TargetRow({ target }: { target: BackupTarget }) {
  const { t } = useTranslation('onboarding')
  const test = useTestBackupTarget()
  const brand = brandOf(target)
  return (
    <ConnectedRow
      mark={
        <BrandTile name={brand} label={target.name}>
          {brand ? undefined : (
            <ServerGlassIcon aria-hidden="true" className="size-6" />
          )}
        </BrandTile>
      }
      name={target.name}
      tone={test.isError ? 'danger' : test.isSuccess ? 'success' : 'muted'}
      detail={
        test.isError
          ? test.error.message
          : test.isSuccess
            ? t('backups.reachable')
            : target.bucket
      }
    >
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={test.isPending}
        onClick={() => test.mutate(target.id)}
      >
        {t(test.isPending ? 'backups.testing' : 'backups.test')}
      </Button>
    </ConnectedRow>
  )
}

function ProtectData() {
  const { t } = useTranslation('onboarding')
  const canProtect = useCanWriteSensitive()
  const [open, setOpen] = useState(false)
  // A target added a moment ago must show in the dialog, so never trust the cache.
  const coverage = useQuery({
    ...backupCoverageQueryOptions(),
    enabled: canProtect,
    refetchOnMount: 'always',
    retry: false,
  })
  const data = coverage.data
  if (!canProtect || !data) return null
  const count = data.resources.filter(
    (r) => r.state === 'unprotected' && !r.scratch,
  ).length
  if (count === 0 && !open) return null
  return (
    <div className="flex flex-wrap items-center gap-3">
      <p className="text-sm text-muted-foreground">
        {t('backups.unprotected', { total: count })}
      </p>
      <Button type="button" onClick={() => setOpen(true)}>
        {t('backups.protect')}
      </Button>
      {open ? (
        <ProtectAllDialog
          open
          onOpenChange={setOpen}
          targets={data.targets}
          defaults={data.defaults}
          scratchCount={data.summary.scratch}
        />
      ) : null}
    </div>
  )
}

function BackupsWizard({ targets }: { targets: readonly BackupTarget[] }) {
  const { t } = useTranslation('onboarding')
  const [part, setPart] = useState<TargetPart>('provider')
  const [done, setDone] = useState(targets.length > 0)
  const stage = done ? 'done' : part
  return (
    <MiniWizard
      title={t(`backups.${stage}`)}
      hint={t(`backups.${stage}Hint`)}
      index={STAGES.indexOf(stage)}
      count={STAGES.length}
      onBack={
        done || part === 'provider'
          ? undefined
          : () => setPart(part === 'keys' ? 'place' : 'provider')
      }
    >
      {done ? (
        <div className="space-y-4">
          <ul className="space-y-2">
            {targets.slice(0, SHOWN).map((target) => (
              <li key={target.id}>
                <TargetRow target={target} />
              </li>
            ))}
          </ul>
          <ProtectData />
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              setPart('provider')
              setDone(false)
            }}
          >
            <PlusGlassIcon aria-hidden="true" />
            {t('wizard.another')}
          </Button>
        </div>
      ) : (
        <TargetSetupForm
          offServerOnly
          guided={{ part, nextLabel: t('wizard.next'), onPart: setPart }}
          onCreated={() => setDone(true)}
        />
      )}
    </MiniWizard>
  )
}

/** BackupsStep connects off-server storage one question at a time, then lets it be checked. */
export default function BackupsStep() {
  const targets = useQuery({ ...backupTargetListQueryOptions(), retry: false })
  if (targets.isPending)
    return <Skeleton aria-hidden="true" className="h-48 w-full rounded-2xl" />
  // An unreadable list still allows adding one; the server answers for the rest.
  return <BackupsWizard targets={targets.data ?? []} />
}

// ref: 4622c7a361e3
