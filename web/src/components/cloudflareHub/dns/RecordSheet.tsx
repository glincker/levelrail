import { useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { toast } from '@/components/ui/toast'
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  DNS_TYPES,
  dnsKey,
  isNotManaged,
  isStale,
  useDnsDryRun,
  useSaveDnsRecord,
  type DnsDryRun,
  type DnsRecord,
  type DnsType,
} from '../../../queries/cloudflareDnsEditor'
import { PlanDiff } from './PlanDiff'
import { isProxiable, validateDraft } from './dnsValidate'

const TTL_AUTO = 1
const TTL_CHOICES = [60, 300, 3600, 86400] as const
const DEFAULT_MX_PRIORITY = '10'

// A bare label or @ is expanded against the zone so the server gets a full name.
function toFqdn(name: string, zone: string): string {
  const n = name.trim().replace(/\.$/, '')
  if (n === '@' || n === '') return zone
  return n === zone || n.endsWith(`.${zone}`) ? n : `${n}.${zone}`
}

export function RecordSheet({
  zone,
  zoneName,
  record,
  onClose,
}: Readonly<{
  zone: string
  zoneName: string
  record?: DnsRecord
  onClose: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const save = useSaveDnsRecord()
  const dry = useDnsDryRun()
  const queryClient = useQueryClient()
  const [forced, setForced] = useState<DnsDryRun | null>(null)
  const [type, setType] = useState(record?.type ?? 'A')
  const [name, setName] = useState(record?.name ?? '@')
  const [content, setContent] = useState(record?.content ?? '')
  const [ttl, setTtl] = useState(record?.ttl ?? TTL_AUTO)
  const [proxied, setProxied] = useState(record?.proxied ?? true)
  const [priority, setPriority] = useState(
    record?.priority === undefined
      ? DEFAULT_MX_PRIORITY
      : String(record.priority),
  )
  const [comment, setComment] = useState(record?.comment ?? '')
  const [touched, setTouched] = useState(false)
  const [error, setError] = useState('')
  const [conflict, setConflict] = useState(false)
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(hubStepUpMessage(e, t)),
  )
  const problem = validateDraft({ type, name, content, priority })
  const showProblem = touched ? problem : null
  const needsPriority = type === 'MX' || type === 'SRV'
  const canProxy = isProxiable(type)

  const body = () => ({
    type,
    name: toFqdn(name, zoneName),
    content: content.trim(),
    ttl: canProxy && proxied ? TTL_AUTO : ttl,
    proxied: canProxy && proxied,
    ...(needsPriority ? { priority: Number(priority) } : {}),
    comment: comment.trim(),
  })
  const send = async (force: boolean) => {
    await save.mutateAsync({
      zone,
      id: record?.id,
      body: body(),
      force,
      modified_at: record?.modified_at,
    })
    toast.add({ type: 'success', title: t('dnsEd.saved') })
    onClose()
  }
  // A stale write reloads the list so the row shows what changed elsewhere.
  const fail = (err: unknown) => {
    if (isStale(err)) {
      void queryClient.invalidateQueries({ queryKey: dnsKey(zone) })
      toast.add({ type: 'error', title: t('dnsEd.stale') })
      onClose()
      return
    }
    setError(err instanceof Error ? err.message : String(err))
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTouched(true)
    setError('')
    if (problem) return
    void send(false).catch((err: unknown) => {
      if (record && isNotManaged(err)) setConflict(true)
      else fail(err)
    })
  }
  // Editing someone else's record previews the forced change first, then asks for step-up.
  const previewForce = () => {
    setError('')
    dry.mutate(
      { zone, id: record?.id, body: body(), force: true },
      { onSuccess: setForced, onError: fail },
    )
  }
  const forceSave = () => {
    setError('')
    void stepUp.run(async () => {
      try {
        await send(true)
      } catch (err) {
        if (isStale(err)) fail(err)
        else throw err
      }
    }, forced?.step_up?.reason)
  }
  const err = (field: 'name' | 'content' | 'priority') =>
    showProblem?.field === field
      ? [{ message: t(`dnsEd.err.${showProblem.error}`) }]
      : undefined

  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-md">
        <SheetHeader>
          <SheetTitle>
            {record ? t('dnsEd.editTitle') : t('dnsEd.addTitle')}
          </SheetTitle>
          <SheetDescription>{zoneName}</SheetDescription>
        </SheetHeader>
        <form
          onSubmit={submit}
          noValidate
          className="grid grid-cols-2 gap-3 px-4 pb-4"
        >
          <Field>
            <FieldLabel>{t('dnsEd.type')}</FieldLabel>
            <NativeSelect
              value={type}
              disabled={record !== undefined}
              onChange={(e) => {
                setType(e.target.value)
                setProxied(isProxiable(e.target.value))
              }}
            >
              {DNS_TYPES.map((v) => (
                <option key={v} value={v}>
                  {v}
                </option>
              ))}
            </NativeSelect>
          </Field>
          <Field>
            <FieldLabel>{t('dnsEd.ttl')}</FieldLabel>
            <NativeSelect
              value={canProxy && proxied ? TTL_AUTO : ttl}
              disabled={canProxy && proxied}
              onChange={(e) => setTtl(Number(e.target.value))}
            >
              <option value={TTL_AUTO}>{t('dnsEd.auto')}</option>
              {[
                ...TTL_CHOICES,
                ...(TTL_CHOICES.some((c) => c === ttl) || ttl === TTL_AUTO
                  ? []
                  : [ttl]),
              ].map((v) => (
                <option key={v} value={v}>
                  {t(`dnsEd.ttlOpt.${v}`, { defaultValue: `${v} s` })}
                </option>
              ))}
            </NativeSelect>
          </Field>
          <Field className="col-span-2" data-invalid={!!err('name')}>
            <FieldLabel>{t('dnsEd.name')}</FieldLabel>
            <Input
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="font-mono"
              autoComplete="off"
              aria-invalid={!!err('name')}
            />
            <FieldError errors={err('name')} />
          </Field>
          <Field
            className={needsPriority ? '' : 'col-span-2'}
            data-invalid={!!err('content')}
          >
            <FieldLabel>{t(`dnsEd.content.${type as DnsType}`)}</FieldLabel>
            <Input
              value={content}
              onChange={(e) => setContent(e.target.value)}
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
              aria-invalid={!!err('content')}
            />
            <FieldError errors={err('content')} />
          </Field>
          {needsPriority ? (
            <Field data-invalid={!!err('priority')}>
              <FieldLabel>{t('dnsEd.priority')}</FieldLabel>
              <Input
                inputMode="numeric"
                value={priority}
                onChange={(e) => setPriority(e.target.value)}
                aria-invalid={!!err('priority')}
              />
              <FieldError errors={err('priority')} />
            </Field>
          ) : null}
          {canProxy ? (
            <div className="col-span-2 flex items-center justify-between gap-3">
              <span id="dns-proxied" className="text-sm">
                {t('dnsEd.proxied')}
                <span className="block text-xs text-muted-foreground">
                  {t('dnsEd.proxiedHint')}
                </span>
              </span>
              <Switch
                aria-labelledby="dns-proxied"
                checked={proxied}
                onCheckedChange={setProxied}
              />
            </div>
          ) : null}
          <Field className="col-span-2">
            <FieldLabel>{t('dnsEd.comment')}</FieldLabel>
            <Input
              value={comment}
              onChange={(e) => setComment(e.target.value)}
              autoComplete="off"
            />
          </Field>
          {conflict ? (
            <div
              role="alert"
              className="col-span-2 grid gap-2 rounded-lg bg-muted p-3 text-sm"
            >
              <p>{t('dnsEd.notManaged')}</p>
              <p className="text-xs text-muted-foreground">
                {t('dnsEd.notManagedBody')}
              </p>
              <Button
                type="button"
                size="sm"
                variant="destructive"
                className="w-fit"
                disabled={dry.isPending}
                onClick={forced ? forceSave : previewForce}
              >
                {forced ? t('dnsEd.applyForced') : t('dnsEd.editAnyway')}
              </Button>
              {forced ? <PlanDiff result={forced} /> : null}
            </div>
          ) : null}
          {error ? (
            <p role="alert" className="col-span-2 text-sm text-destructive">
              {error}
            </p>
          ) : null}
          <SheetFooter className="col-span-2 flex-row justify-end p-0">
            <Button type="button" variant="ghost" onClick={onClose}>
              {t('dnsEd.cancel')}
            </Button>
            <Button type="submit" disabled={save.isPending}>
              {t('dnsEd.save')}
            </Button>
          </SheetFooter>
        </form>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: efa89dde6f1f
