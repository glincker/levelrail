import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useTextFilePick } from '@/hooks/useTextFilePick'
import {
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  ClockGlassIcon,
  LoaderCircleGlassIcon,
  RotateCcwGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Label } from '@/components/ui/label'
import {
  rotateJobQueryOptions,
  rotatePlanQueryOptions,
  useApplyRotate,
  type RotateAction,
  type RotateFiles,
  type RotateItem,
  type RotateItemStatus,
  type RotateSelection,
} from '../../queries/tlsRotate'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { SpinIcon } from '@/components/ui/levelrail-loader'
import { ClipReveal } from '@/components/ui/ClipReveal'

const GROUP_ORDER: readonly RotateAction[] = [
  'reissue_acme',
  'replace_upload',
  'company_ca_request',
  'upload_needed',
]

function StatusIcon({ status }: { status: RotateItemStatus }) {
  const cls = 'size-4 shrink-0'
  switch (status) {
    case 'done':
      return (
        <CircleCheckGlassIcon
          className={`${cls} text-tone-success`}
          aria-hidden="true"
        />
      )
    case 'failed':
      return (
        <CircleXGlassIcon
          className={`${cls} text-tone-danger`}
          aria-hidden="true"
        />
      )
    case 'rolled_back':
      return (
        <RotateCcwGlassIcon
          className={`${cls} text-tone-warning`}
          aria-hidden="true"
        />
      )
    case 'running':
      return (
        <SpinIcon
          icon={LoaderCircleGlassIcon}
          className={`${cls} lr-spin text-muted-foreground motion-reduce:animate-none`}
          aria-hidden="true"
        />
      )
    default:
      return (
        <ClockGlassIcon
          className={`${cls} text-muted-foreground`}
          aria-hidden="true"
        />
      )
  }
}

function FileField({
  label,
  onText,
}: {
  label: string
  onText: (text: string) => void
}) {
  const picker = useTextFilePick()
  return (
    <div className="min-w-0">
      <label className="flex min-w-0 flex-col gap-1 text-xs text-muted-foreground">
        {label}
        <input
          type="file"
          className="w-full min-w-0 text-xs file:mr-2 file:rounded file:border file:border-border file:bg-card file:px-2 file:py-1"
          onChange={(e) => {
            void picker.read(e.target.files?.[0]).then((text) => {
              if (text !== null) onText(text)
            })
          }}
        />
      </label>
      {picker.error ? (
        <p role="alert" className="mt-1 text-xs text-tone-danger">
          {picker.error}
        </p>
      ) : null}
    </div>
  )
}

function PlanItem({
  item,
  upload,
  files,
  onUpload,
  onFiles,
}: {
  item: RotateItem
  upload: boolean
  files: RotateFiles | undefined
  onUpload: (on: boolean) => void
  onFiles: (next: RotateFiles) => void
}) {
  const { t } = useTranslation('certRotate')
  const canChoose = item.kind === 'library'
  return (
    <li className="space-y-1.5 px-3 py-2">
      <div className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 flex-1 truncate font-mono text-sm">
          <ClipReveal text={item.name} />
          {item.name}
        </span>
        <Badge variant={item.risk === 'medium' ? 'warning' : 'default'}>
          {t(`risk.${item.risk}`)}
        </Badge>
        {canChoose ? (
          <Button
            size="xs"
            variant="outline"
            aria-pressed={upload}
            onClick={() => {
              onUpload(!upload)
            }}
          >
            {upload ? t('askCa') : t('haveFiles')}
          </Button>
        ) : null}
      </div>
      {item.hosts.length > 0 ? (
        <p className="truncate text-xs text-muted-foreground">
          <ClipReveal text={item.hosts.join(', ')} />
          {item.hosts.join(', ')}
        </p>
      ) : null}
      {upload ? (
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <FileField
            label={t('certFile')}
            onText={(cert) => {
              onFiles({ cert, key: files?.key ?? '' })
            }}
          />
          <FileField
            label={t('keyFile')}
            onText={(key) => {
              onFiles({ cert: files?.cert ?? '', key })
            }}
          />
        </div>
      ) : null}
    </li>
  )
}

function Progress({ jobId }: { jobId: string }) {
  const { t } = useTranslation('certRotate')
  const job = useQuery(rotateJobQueryOptions(jobId))
  const items = job.data?.items ?? []
  return (
    <div className="space-y-2" aria-live="polite">
      <p className="text-sm font-medium">
        {t(`jobStatus.${job.data?.status ?? 'running'}`)}
      </p>
      <ul className="divide-y divide-border rounded-lg border border-border bg-card">
        {items.map((it) => (
          <li key={`${it.kind}:${it.id}`} className="flex gap-2 px-3 py-2">
            <StatusIcon status={it.status} />
            <div className="min-w-0 flex-1">
              <TruncatedText
                as="p"
                text={it.name}
                className="truncate font-mono text-sm"
              />
              <p className="text-xs text-muted-foreground">
                {t(`status.${it.status}`)}
                {it.rolled_back ? ` · ${t('rolledBack')}` : ''}
                {it.task ? ` · ${t(`task.${it.task}`)}` : ''}
              </p>
              {it.detail ? (
                <p className="text-xs break-words text-muted-foreground">
                  {it.detail}
                </p>
              ) : null}
              {(it.swap_check ?? [])
                .filter((h) => !h.ok)
                .map((h) => (
                  <p key={h.host} className="text-xs text-tone-danger">
                    {h.host}: {h.detail}
                  </p>
                ))}
            </div>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** Plan, confirm and follow a rotation of several certificates. Open while selection is set. */
export function CertRotateDialog({
  selection,
  onClose,
}: {
  selection: RotateSelection | null
  onClose: () => void
}) {
  const { t } = useTranslation('certRotate')
  const [extra, setExtra] = useState<'key' | 'issuer' | null>(null)
  const [uploads, setUploads] = useState<string[]>([])
  const [files, setFiles] = useState<Record<string, RotateFiles>>({})
  const [keepGoing, setKeepGoing] = useState(false)
  const [confirmLost, setConfirmLost] = useState(false)
  const [jobId, setJobId] = useState<string | null>(null)
  const apply = useApplyRotate()

  const base = selection
  const baseQuery = useQuery(rotatePlanQueryOptions(base, []))
  const seed = baseQuery.data?.items.find((i) => i.key_fingerprint)
  const effective: RotateSelection | null = !base
    ? null
    : extra === 'key' && seed?.key_fingerprint
      ? { ...base, key_fingerprint: seed.key_fingerprint }
      : extra === 'issuer' && seed?.issuer
        ? { ...base, issuer: seed.issuer }
        : base
  const plan = useQuery(rotatePlanQueryOptions(effective, uploads))
  const items = plan.data?.items ?? []
  const missing = uploads.filter(
    (id) =>
      items.some((i) => i.id === id) && !(files[id]?.cert && files[id].key),
  )
  const risky = (plan.data?.summary.hosts_at_risk ?? []).length

  const reset = () => {
    setExtra(null)
    setUploads([])
    setFiles({})
    setKeepGoing(false)
    setConfirmLost(false)
    setJobId(null)
    apply.reset()
  }
  const close = () => {
    reset()
    onClose()
  }
  const start = useMutation({
    mutationFn: async () => {
      if (!effective) return
      const job = await apply.mutateAsync({
        selection: effective,
        files: Object.fromEntries(
          uploads.map((id) => [id, files[id] ?? { cert: '', key: '' }]),
        ),
        continueOnError: keepGoing,
        confirmLostHosts: confirmLost,
      })
      setJobId(job.id)
      setFiles({})
    },
  })

  return (
    <ModalShell
      open={selection !== null}
      onOpenChange={(next) => {
        if (!next) close()
      }}
      size="lg"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('title')}</DialogTitle>
          <DialogDescription>{t('description')}</DialogDescription>
        </ModalHeader>
        {jobId ? (
          <Progress jobId={jobId} />
        ) : plan.isPending ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('planning')}
          </p>
        ) : plan.isError ? (
          <LoadError error={plan.error} onRetry={() => void plan.refetch()} />
        ) : (
          <div className="max-h-[55dvh] space-y-3 overflow-y-auto pr-1">
            <div className="flex flex-wrap gap-2">
              <Button
                size="xs"
                variant={extra === 'key' ? 'default' : 'outline'}
                disabled={!seed?.key_fingerprint}
                aria-pressed={extra === 'key'}
                onClick={() => {
                  setExtra(extra === 'key' ? null : 'key')
                }}
              >
                {t('alsoKey')}
              </Button>
              <Button
                size="xs"
                variant={extra === 'issuer' ? 'default' : 'outline'}
                disabled={!seed?.issuer}
                aria-pressed={extra === 'issuer'}
                onClick={() => {
                  setExtra(extra === 'issuer' ? null : 'issuer')
                }}
              >
                {t('alsoIssuer')}
              </Button>
            </div>
            {GROUP_ORDER.map((action) => {
              const group = items.filter((i) => i.action === action)
              if (group.length === 0) return null
              return (
                <section key={action} className="space-y-1">
                  <h3 className="text-sm font-semibold">
                    {t(`group.${action}.title`, { count: group.length })}
                  </h3>
                  <p className="text-xs text-muted-foreground">
                    {t(`group.${action}.body`)}
                  </p>
                  <ul className="divide-y divide-border rounded-lg border border-border bg-card">
                    {group.map((item) => (
                      <PlanItem
                        key={`${item.kind}:${item.id}`}
                        item={item}
                        upload={uploads.includes(item.id)}
                        files={files[item.id]}
                        onUpload={(on) => {
                          setUploads(
                            on
                              ? [...uploads, item.id]
                              : uploads.filter((u) => u !== item.id),
                          )
                        }}
                        onFiles={(next) => {
                          setFiles({ ...files, [item.id]: next })
                        }}
                      />
                    ))}
                  </ul>
                </section>
              )
            })}
            {risky > 0 ? (
              <p
                role="status"
                className="rounded-md border border-tone-warning-border bg-tone-warning-soft p-3 text-xs"
              >
                {t('hostsAtRisk', { count: risky })}:{' '}
                {plan.data?.summary.hosts_at_risk.join(', ')}
              </p>
            ) : null}
            <div className="space-y-2">
              <Label className="flex items-center gap-2 text-sm font-normal">
                <Checkbox checked={keepGoing} onCheckedChange={setKeepGoing} />
                {t('keepGoing')}
              </Label>
              <Label className="flex items-center gap-2 text-sm font-normal">
                <Checkbox
                  checked={confirmLost}
                  onCheckedChange={setConfirmLost}
                />
                {t('confirmLost')}
              </Label>
            </div>
            {start.error ? (
              <p role="alert" className="text-sm text-tone-danger">
                {start.error.message}
              </p>
            ) : null}
          </div>
        )}
        <ModalFooter>
          <Button variant="outline" onClick={close}>
            {t('close')}
          </Button>
          {jobId === null && plan.data ? (
            <Button
              writeAction
              disabled={
                items.length === 0 || missing.length > 0 || start.isPending
              }
              onClick={() => {
                start.mutate()
              }}
            >
              {missing.length > 0
                ? t('filesMissing')
                : t('start', { count: items.length })}
            </Button>
          ) : null}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: 71ee2ee75b5c
