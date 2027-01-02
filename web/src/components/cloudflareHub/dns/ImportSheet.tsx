import { useState, type ChangeEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { SegmentedControl } from '@/components/ui/segmented-control'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import { CfApiError } from '../../../queries/cloudflareApi'
import {
  useImportDns,
  type DnsFormat,
  type DnsImportResult,
  type ImportMode,
} from '../../../queries/cloudflareDnsEditor'
import { useTextFilePick } from '../../../hooks/useTextFilePick'
import { PlanDiff } from './PlanDiff'

export function ImportSheet({
  zone,
  zoneName,
  onClose,
}: Readonly<{ zone: string; zoneName: string; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const imp = useImportDns()
  const picker = useTextFilePick()
  const [format, setFormat] = useState<DnsFormat>('bind')
  const [mode, setMode] = useState<ImportMode>('merge')
  const [content, setContent] = useState('')
  const [plan, setPlan] = useState<DnsImportResult | null>(null)
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(hubStepUpMessage(e, t)),
  )
  const reset = () => {
    setPlan(null)
    setError('')
  }
  // Bad BIND input answers invalid_zone_file with the failing line.
  const fail = (e: unknown) => {
    if (e instanceof CfApiError && e.line !== undefined) {
      const reason = e.message.replace(/^line \d+:\s*/i, '')
      setError(`${t('dnsEd.importLine', { line: e.line })}: ${reason}`)
      return
    }
    setError(e instanceof Error ? e.message : String(e))
  }
  const preview = () => {
    reset()
    imp.mutate(
      { zone, format, content, mode, dry_run: true },
      { onSuccess: setPlan, onError: fail },
    )
  }
  // The server answers step_up_required for replace or bulk applies; the hook retries after verifying.
  const apply = () => {
    setError('')
    void stepUp.run(
      async () => {
        const res = await imp.mutateAsync({
          zone,
          format,
          content,
          mode,
          dry_run: false,
        })
        if (res.errors.length > 0) {
          setPlan(res)
          return
        }
        toast.add({ type: 'success', title: t('dnsEd.importApplied') })
        onClose()
      },
      plan?.step_up?.reason ??
        (mode === 'replace' ? t('dnsEd.replaceReason') : undefined),
    )
  }
  const onFile = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    void picker.read(file).then((text) => {
      if (text === null) return
      setFormat(file.name.toLowerCase().endsWith('.json') ? 'json' : 'bind')
      setContent(text)
      reset()
    })
  }
  const changes = plan
    ? plan.plan.create.length +
      plan.plan.update.length +
      plan.plan.delete.length
    : 0
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-xl">
        <SheetHeader>
          <SheetTitle>{t('dnsEd.importTitle')}</SheetTitle>
          <SheetDescription>{zoneName}</SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          <div className="flex flex-wrap items-center gap-2">
            <SegmentedControl
              aria-label={t('dnsEd.format')}
              value={format}
              onValueChange={(v) => {
                setFormat(v)
                reset()
              }}
              options={[
                { value: 'bind', label: t('dnsEd.formatBind') },
                { value: 'json', label: t('dnsEd.formatJson') },
              ]}
            />
            <SegmentedControl
              aria-label={t('dnsEd.mode')}
              value={mode}
              onValueChange={(v) => {
                setMode(v)
                reset()
              }}
              options={[
                { value: 'merge', label: t('dnsEd.modeMerge') },
                { value: 'replace', label: t('dnsEd.modeReplace') },
              ]}
            />
            <label className="ml-auto cursor-pointer rounded-md bg-muted px-2.5 py-1.5 text-xs focus-within:outline-2 focus-within:outline-ring">
              {t('dnsEd.chooseFile')}
              <input
                type="file"
                accept=".txt,.zone,.bind,.json,text/plain,application/json"
                className="sr-only"
                onChange={onFile}
              />
            </label>
          </div>
          {mode === 'replace' ? (
            <p className="text-xs text-muted-foreground">
              {t('dnsEd.replaceHint')}
            </p>
          ) : null}
          <Textarea
            aria-label={t('dnsEd.paste')}
            placeholder={t('dnsEd.paste')}
            value={content}
            spellCheck={false}
            className="min-h-40 font-mono text-xs"
            onChange={(e) => {
              setContent(e.target.value)
              reset()
            }}
          />
          {picker.error ? (
            <p role="alert" className="text-sm text-destructive">
              {picker.error}
            </p>
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
          {plan ? <PlanDiff result={plan} /> : null}
        </div>
        <SheetFooter className="flex-row justify-end">
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('dnsEd.cancel')}
          </Button>
          <Button
            type="button"
            variant="outline"
            disabled={content.trim() === '' || imp.isPending}
            onClick={preview}
          >
            {t('dnsEd.preview')}
          </Button>
          <Button
            type="button"
            disabled={!plan || changes === 0 || imp.isPending}
            onClick={apply}
          >
            {t('dnsEd.applyImport')}
          </Button>
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: d703b17c3580
