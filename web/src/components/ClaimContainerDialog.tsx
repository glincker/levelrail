import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { toast } from '@/components/ui/toast'
import { useAdoptDiscovery, useRecordInPlace } from '../queries/adoptDiscovery'
import { useClaimOrphanedContainer } from '../queries/containers'

// Client-side preview of the name the server derives when none is typed.
function slugFromContainerName(containerName: string): string {
  return containerName
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, '-')
    .replace(/^-+|-+$/g, '')
}

type Choice = 'keep' | 'copy'

function ClaimBody({
  containerName,
  onClose,
}: {
  containerName: string
  onClose: () => void
}) {
  const { t } = useTranslation('migrate')
  const { t: tx } = useTranslation('externalApps')
  const [choice, setChoice] = useState<Choice>('keep')
  const [name, setName] = useState(() => slugFromContainerName(containerName))
  const [accepted, setAccepted] = useState(false)
  const navigate = useNavigate()
  const discovery = useAdoptDiscovery()
  const record = useRecordInPlace()
  const claim = useClaimOrphanedContainer()

  const isThis = (c: { name: string }) =>
    c.name.replace(/^\//, '') === containerName
  const stack = discovery.data?.candidates.find((c) =>
    c.containers.some(isThis),
  )
  const found = stack?.containers.find(isThis)
  const mounts = found?.mounts.map((m) => m.target) ?? []
  const env = found?.env.map((e) => e.name) ?? []
  const pending = record.isPending || claim.isPending
  const error = record.error ?? claim.error
  const ready =
    choice === 'keep'
      ? true
      : accepted && name.trim() !== '' && !discovery.isPending

  function submit() {
    if (choice === 'keep') {
      record.mutate(stack?.id ?? containerName, {
        onSuccess: (res) => {
          onClose()
          const kept = res.plan.records[0]?.name ?? containerName
          void navigate({ to: '/external-apps/$name', params: { name: kept } })
          toast.add({
            title: t('inPlace.done', { name: containerName }),
            type: 'success',
          })
        },
      })
      return
    }
    claim.mutate(
      { containerName, name: name.trim(), acceptLosses: accepted },
      {
        onSuccess: (created) => {
          onClose()
          toast.add({
            title: t('inPlace.created', { name: created.name }),
            type: 'success',
          })
          void navigate({ to: '/apps/$name', params: { name: created.name } })
        },
      },
    )
  }

  return (
    <div className="space-y-4 text-sm">
      <RadioGroup
        value={choice}
        onValueChange={(v) => {
          setChoice(v as Choice)
          record.reset()
          claim.reset()
        }}
      >
        <label className="flex items-start gap-2">
          <RadioGroupItem value="keep" />
          <span>
            <span className="font-medium">{t('inPlace.choiceKeep')}</span>
            <span className="text-muted-foreground block">{tx('explain')}</span>
          </span>
        </label>
        <label className="flex items-start gap-2">
          <RadioGroupItem value="copy" />
          <span>
            <span className="font-medium">{t('inPlace.choiceCopy')}</span>
            <span className="text-muted-foreground block">
              {t('inPlace.copyExplain')}
            </span>
          </span>
        </label>
      </RadioGroup>
      {choice === 'copy' && !discovery.isPending && (
        <div className="space-y-3">
          <Banner variant="warning" title={t('inPlace.lostTitle')}>
            {!found && <p>{t('inPlace.lostUnknown')}</p>}
            {found && mounts.length === 0 && env.length === 0 && (
              <p>{t('inPlace.lostNone')}</p>
            )}
            {mounts.length > 0 && (
              <p className="break-all">
                {t('inPlace.lostMounts', { list: mounts.join(', ') })}
              </p>
            )}
            {env.length > 0 && (
              <p className="break-all">
                {t('inPlace.lostEnv', { list: env.join(', ') })}
              </p>
            )}
          </Banner>
          <label className="flex items-center gap-2">
            <Checkbox
              checked={accepted}
              onCheckedChange={(v) => {
                setAccepted(v === true)
              }}
            />
            {t('inPlace.accept')}
          </label>
          <div className="space-y-1.5">
            <Label htmlFor="claim-app-name">{t('inPlace.appName')}</Label>
            <Input
              id="claim-app-name"
              value={name}
              onChange={(e) => {
                setName(e.target.value)
              }}
            />
          </div>
        </div>
      )}
      {error ? <Banner variant="critical" title={error.message} /> : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('inPlace.cancel')}
        </Button>
        <Button type="button" disabled={!ready || pending} onClick={submit}>
          {choice === 'keep' ? t('inPlace.record') : t('inPlace.create')}
        </Button>
      </ModalFooter>
    </div>
  )
}

export function ClaimContainerDialog({
  containerName,
  open,
  onOpenChange,
}: {
  containerName: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('migrate')
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      title={t('inPlace.dialogTitle', { name: containerName })}
    >
      {open ? (
        <ClaimBody
          containerName={containerName}
          onClose={() => {
            onOpenChange(false)
          }}
        />
      ) : null}
    </ModalShell>
  )
}
