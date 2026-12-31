import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import {
  providerPoolKeys,
  useAdoptMachines,
  useAdoptionJob,
  useCancelAdoption,
} from '../../queries/providerPool'
import type {
  AdoptJob,
  AdoptJobItem,
  ProviderMachine,
} from '../../types/providerPool'
import { TruncatedText } from '@/components/ui/TruncatedText'

const SETTLED = new Set(['done', 'cancelled'])

function hostKeysOf(item: AdoptJobItem) {
  return item.result?.status === 'pending_host_key'
    ? (item.result.host_keys ?? [])
    : []
}

function HostKeyChoice({
  machine,
  item,
  picked,
  onPick,
}: Readonly<{
  machine: ProviderMachine | undefined
  item: AdoptJobItem
  picked: string | undefined
  onPick: (fingerprint: string) => void
}>) {
  const { t } = useTranslation('cloudAccounts')
  const keys = hostKeysOf(item)
  const name = machine?.name ?? item.machine_id
  return (
    <fieldset className="space-y-1">
      <legend className="text-sm font-medium">{name}</legend>
      {keys.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('adopt.noHostKey')}</p>
      ) : (
        keys.map((k) => (
          <label
            key={k.fingerprint}
            className="flex items-center gap-2 text-xs"
          >
            <input
              type="radio"
              name={`hostkey-${item.machine_id}`}
              checked={picked === k.fingerprint}
              onChange={() => {
                onPick(k.fingerprint)
              }}
            />
            <span className="text-muted-foreground">{k.type}</span>
            <code className="font-mono break-all">{k.fingerprint}</code>
          </label>
        ))
      )}
    </fieldset>
  )
}

function ProgressRows({
  job,
  machines,
}: Readonly<{ job: AdoptJob; machines: ProviderMachine[] }>) {
  const { t } = useTranslation('cloudAccounts')
  return (
    <ul className="divide-y divide-border rounded-md border text-sm">
      {job.items.map((item) => {
        const status = item.result?.status ?? item.state
        const m = machines.find((x) => x.id === item.machine_id)
        return (
          <li key={item.machine_id} className="space-y-1 px-3 py-2">
            <div className="flex items-center justify-between gap-2">
              <TruncatedText
                as="span"
                text={m?.name ?? item.machine_id}
                className="truncate font-medium"
              />
              <span
                className={
                  status === 'failed'
                    ? 'text-xs text-destructive'
                    : 'text-xs text-muted-foreground'
                }
              >
                {t(`adopt.status.${status}`, { defaultValue: status })}
              </span>
            </div>
            {item.result?.error ? (
              <p role="alert" className="text-xs text-destructive">
                {item.result.error}
              </p>
            ) : null}
            {item.result?.next_step ? (
              <p className="text-xs">
                {t('adopt.nextStep', { step: item.result.next_step })}
              </p>
            ) : null}
            {item.result?.public_key ? (
              <div className="space-y-1">
                <p className="text-xs">{t('adopt.installKey')}</p>
                <code className="block font-mono text-xs break-all">
                  {item.result.public_key}
                </code>
              </div>
            ) : null}
            {(item.result?.warnings ?? []).map((w) => (
              <p key={w} className="text-xs text-muted-foreground">
                {w}
              </p>
            ))}
          </li>
        )
      })}
    </ul>
  )
}

// Step 1 scans and asks to confirm the host key, step 2 runs the adoption and follows it.
export function AdoptMachineDialog({
  accountId,
  machines,
  open,
  onOpenChange,
}: Readonly<{
  accountId: string
  machines: ProviderMachine[]
  open: boolean
  onOpenChange: (open: boolean) => void
}>) {
  const { t } = useTranslation('cloudAccounts')
  const qc = useQueryClient()
  const adopt = useAdoptMachines(accountId)
  const cancel = useCancelAdoption(accountId)
  const [jobId, setJobId] = useState<string | null>(null)
  const [confirmed, setConfirmed] = useState(false)
  const [picked, setPicked] = useState<Record<string, string>>({})
  const jobQuery = useAdoptionJob(jobId)
  const job = jobQuery.data

  const settled = job ? SETTLED.has(job.state) : false
  const needsKey = job
    ? job.items.filter((i) => i.result?.status === 'pending_host_key')
    : []
  const step = confirmed || (settled && needsKey.length === 0) ? 2 : 1
  const allPicked = needsKey.every((i) => picked[i.machine_id] !== undefined)

  function start(hostKeys?: Record<string, string>) {
    adopt.mutate(
      {
        machine_ids: hostKeys
          ? Object.keys(hostKeys)
          : machines.map((m) => m.id),
        host_keys: hostKeys,
      },
      {
        onSuccess: (j) => {
          setJobId(j.id)
          setConfirmed(hostKeys !== undefined)
        },
      },
    )
  }

  function close(next: boolean) {
    onOpenChange(next)
    if (!next) {
      void qc.invalidateQueries({
        queryKey: providerPoolKeys.machines(accountId),
      })
      setJobId(null)
      setConfirmed(false)
      setPicked({})
      adopt.reset()
    }
  }

  return (
    <ModalShell open={open} onOpenChange={close} size="md" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('adopt.title', { count: machines.length })}
          </DialogTitle>
          <DialogDescription>
            {step === 1 ? t('adopt.stepHostKey') : t('adopt.stepProgress')}
          </DialogDescription>
        </ModalHeader>
        {adopt.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{adopt.error.message}</AlertDescription>
          </Alert>
        ) : null}
        {jobQuery.isError && !job ? (
          <LoadError
            error={jobQuery.error}
            onRetry={() => void jobQuery.refetch()}
          />
        ) : null}
        {step === 1 ? (
          jobId === null ? (
            <ul className="text-sm">
              {machines.map((m) => (
                <li key={m.id}>
                  {m.name}
                  {m.ipv4 ? (
                    <span className="ml-2 font-mono text-xs text-muted-foreground">
                      {m.ipv4}
                    </span>
                  ) : null}
                </li>
              ))}
            </ul>
          ) : !settled || !job ? (
            <p role="status" className="text-sm text-muted-foreground">
              {t('adopt.scanning')}
            </p>
          ) : (
            <div className="space-y-3">
              <p className="text-xs text-muted-foreground">
                {t('adopt.confirmHint')}
              </p>
              {needsKey.map((item) => (
                <HostKeyChoice
                  key={item.machine_id}
                  machine={machines.find((m) => m.id === item.machine_id)}
                  item={item}
                  picked={picked[item.machine_id]}
                  onPick={(fp) => {
                    setPicked((p) => ({ ...p, [item.machine_id]: fp }))
                  }}
                />
              ))}
            </div>
          )
        ) : job ? (
          <ProgressRows job={job} machines={machines} />
        ) : (
          <p role="status" className="text-sm text-muted-foreground">
            {t('adopt.starting')}
          </p>
        )}
        <ModalFooter>
          {step === 2 && job && !settled ? (
            <Button
              variant="outline"
              size="sm"
              disabled={cancel.isPending}
              onClick={() => {
                if (jobId) cancel.mutate(jobId)
              }}
            >
              {t('adopt.cancel')}
            </Button>
          ) : (
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                close(false)
              }}
            >
              {step === 2 && settled ? t('adopt.close') : t('adopt.dismiss')}
            </Button>
          )}
          {step === 1 && jobId === null ? (
            <Button
              size="sm"
              disabled={adopt.isPending}
              onClick={() => {
                start()
              }}
            >
              {t('adopt.scan')}
            </Button>
          ) : null}
          {step === 1 && jobId !== null && settled && needsKey.length > 0 ? (
            <Button
              size="sm"
              disabled={!allPicked || adopt.isPending}
              onClick={() => {
                start(picked)
              }}
            >
              {t('adopt.confirm')}
            </Button>
          ) : null}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: 0462525f45dd
