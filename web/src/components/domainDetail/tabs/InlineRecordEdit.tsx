import { useId, useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  dnsKey,
  isNotManaged,
  isStale,
  useDnsDryRun,
  useSaveDnsRecord,
  type DnsDryRun,
  type DnsRecord,
} from '../../../queries/cloudflareDnsEditor'
import { PlanDiff } from '../../cloudflareHub/dns/PlanDiff'
import { isProxiable, validateDraft } from '../../cloudflareHub/dns/dnsValidate'

const TTL_AUTO = 1
const TTL_CHOICES = [60, 300, 3600, 86400] as const
// Types without extra fields; others keep their type and edit in the full editor.
const SIMPLE_TYPES = ['A', 'AAAA', 'CNAME', 'TXT'] as const

// Edits name, type, content, TTL and proxy in place; the server previews the change before it applies.
export default function InlineRecordEdit({
  zone,
  record,
  onClose,
  onFull,
}: Readonly<{
  zone: string
  record: DnsRecord
  onClose: () => void
  onFull: () => void
}>) {
  const { t } = useTranslation('domainDetail')
  const { t: tHub } = useTranslation('cloudflareHub')
  const queryClient = useQueryClient()
  const save = useSaveDnsRecord()
  const dry = useDnsDryRun()
  const id = useId()
  const [type, setType] = useState(record.type)
  const [name, setName] = useState(record.name)
  const [content, setContent] = useState(record.content)
  const [ttl, setTtl] = useState(record.ttl)
  const [proxied, setProxied] = useState(record.proxied)
  const [plan, setPlan] = useState<DnsDryRun | null>(null)
  const [error, setError] = useState('')
  const [foreign, setForeign] = useState(false)
  const canProxy = isProxiable(type)
  const typeLocked = !SIMPLE_TYPES.some((x) => x === record.type)
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(hubStepUpMessage(e, tHub)),
  )
  const problem = validateDraft({
    type,
    name,
    content,
    priority: String(record.priority ?? ''),
  })
  const nameError =
    problem?.field === 'name' ? tHub(`dnsEd.err.${problem.error}`) : ''
  const contentError =
    problem?.field === 'content' ? tHub(`dnsEd.err.${problem.error}`) : ''
  const effTtl = canProxy && proxied ? TTL_AUTO : ttl
  const changed =
    type !== record.type ||
    name.trim() !== record.name ||
    content.trim() !== record.content ||
    effTtl !== record.ttl ||
    (canProxy && proxied !== record.proxied)
  const body = () => ({
    ...(type === record.type ? {} : { type }),
    ...(name.trim() === record.name ? {} : { name: name.trim() }),
    content: content.trim(),
    ttl: effTtl,
    proxied: canProxy && proxied,
  })

  const fail = (err: unknown) => {
    if (isStale(err)) {
      void queryClient.invalidateQueries({ queryKey: dnsKey(zone) })
      toast.add({ type: 'error', title: tHub('dnsEd.stale') })
      onClose()
      return
    }
    if (isNotManaged(err)) {
      setForeign(true)
      return
    }
    setPlan(null)
    setError(hubStepUpMessage(err, tHub))
  }
  const review = (e: FormEvent) => {
    e.preventDefault()
    setError('')
    setForeign(false)
    if (nameError || contentError || !changed) return
    dry.mutate(
      { zone, id: record.id, body: body() },
      { onSuccess: setPlan, onError: fail },
    )
  }
  const send = async () => {
    await save.mutateAsync({
      zone,
      id: record.id,
      body: body(),
      modified_at: record.modified_at,
    })
    toast.add({ type: 'success', title: tHub('dnsEd.saved') })
    onClose()
  }
  const apply = () => {
    setError('')
    const run = () => send().catch(fail)
    if (plan?.step_up?.required) {
      void stepUp.run(async () => {
        await send()
      }, plan.step_up.reason)
    } else {
      void run()
    }
  }

  return (
    <div role="row" className="col-span-full">
      <form
        role="cell"
        aria-label={t('dns.inline.form', { name: record.name })}
        onSubmit={review}
        noValidate
        className="grid gap-2 rounded-md bg-muted/40 p-2"
      >
        <div className="flex flex-wrap items-end gap-3">
          <label htmlFor={`${id}-y`} className="grid gap-1">
            <span className="text-xs text-muted-foreground">
              {t('dns.type')}
            </span>
            <NativeSelect
              id={`${id}-y`}
              value={type}
              disabled={typeLocked}
              onChange={(e) => {
                setType(e.target.value)
                setPlan(null)
              }}
            >
              {(typeLocked ? [record.type] : SIMPLE_TYPES).map((v) => (
                <option key={v} value={v}>
                  {v}
                </option>
              ))}
            </NativeSelect>
          </label>
          <label htmlFor={`${id}-n`} className="grid min-w-40 flex-1 gap-1">
            <span className="text-xs text-muted-foreground">
              {t('dns.name')}
            </span>
            <Input
              id={`${id}-n`}
              value={name}
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
              aria-invalid={nameError !== ''}
              onChange={(e) => {
                setName(e.target.value)
                setPlan(null)
              }}
            />
          </label>
          <label htmlFor={`${id}-c`} className="grid min-w-48 flex-1 gap-1">
            <span className="text-xs text-muted-foreground">
              {t('dns.content')}
            </span>
            <Input
              id={`${id}-c`}
              value={content}
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
              aria-invalid={contentError !== ''}
              onChange={(e) => {
                setContent(e.target.value)
                setPlan(null)
              }}
            />
          </label>
          <label htmlFor={`${id}-t`} className="grid gap-1">
            <span className="text-xs text-muted-foreground">
              {t('dns.ttl')}
            </span>
            <NativeSelect
              id={`${id}-t`}
              value={effTtl}
              disabled={canProxy && proxied}
              onChange={(e) => {
                setTtl(Number(e.target.value))
                setPlan(null)
              }}
            >
              <option value={TTL_AUTO}>{t('dns.auto')}</option>
              {[
                ...TTL_CHOICES,
                ...(TTL_CHOICES.some((c) => c === ttl) || ttl === TTL_AUTO
                  ? []
                  : [ttl]),
              ].map((v) => (
                <option key={v} value={v}>
                  {tHub(`dnsEd.ttlOpt.${v}`, { defaultValue: `${v} s` })}
                </option>
              ))}
            </NativeSelect>
          </label>
          {canProxy ? (
            <label className="flex items-center gap-2 pb-1.5 text-xs">
              <Switch
                size="sm"
                checked={proxied}
                aria-label={t('dns.proxied')}
                onCheckedChange={(v) => {
                  setProxied(v)
                  setPlan(null)
                }}
              />
              {t('dns.proxied')}
            </label>
          ) : null}
          <div className="ml-auto flex items-center gap-2">
            <Button type="button" size="sm" variant="ghost" onClick={onClose}>
              {tHub('dnsEd.cancel')}
            </Button>
            {plan ? (
              <Button
                type="button"
                size="sm"
                disabled={save.isPending}
                onClick={apply}
              >
                {t('dns.inline.apply')}
              </Button>
            ) : (
              <Button
                type="submit"
                size="sm"
                disabled={!changed || dry.isPending}
              >
                {t('dns.inline.review')}
              </Button>
            )}
          </div>
        </div>
        {nameError || contentError ? (
          <p role="alert" className="text-xs text-destructive">
            {nameError || contentError}
          </p>
        ) : null}
        {plan ? <PlanDiff result={plan} /> : null}
        {foreign ? (
          <p role="alert" className="flex flex-wrap items-center gap-2 text-sm">
            {tHub('dnsEd.notManaged')}
            <Button type="button" size="sm" variant="outline" onClick={onFull}>
              {t('dns.inline.fullEditor')}
            </Button>
          </p>
        ) : null}
        {error ? (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        ) : null}
        {stepUp.dialog}
      </form>
    </div>
  )
}

// ref: 3aa3ca73f23a
