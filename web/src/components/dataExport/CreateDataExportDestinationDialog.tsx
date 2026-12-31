import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { PresetCards } from '../schedule/PresetCards'
import { RecommendFirstShell } from '../schedule/RecommendFirstShell'
import {
  exportPresetsFor,
  matchExportPreset,
} from '../../lib/dataExportPresets'
import { ArrowLeftGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { DestinationGallery, KindMark } from './DestinationGallery'
import { VendorFields } from './VendorFields'
import { OpenSearchFields } from './OpenSearchFields'
import { AuditSinkFields } from './AuditSinkFields'
import { useDataExportDestinationForm } from './useDataExportDestinationForm'
import { isAuditStreamKind } from '../../lib/auditSink'
import type { DataExportKind } from '../../types/dataExport'
import {
  hasAppFilter,
  isLogKind,
  isMetricsKind,
  isVendorKind,
  KIND_KEYS,
  LEVEL_KEYS,
  LEVELS,
} from '../../lib/dataExportForm'
import { useStorageDestinationsOptional } from '../../queries/storage'
import { useTestDataExportDestination } from '../../queries/dataExport'
import { SavedConnectionTest } from '../SavedConnectionTest'
import { toast } from '@/components/ui/toast'
import { PasteToFill, type PasteFilled } from '../forms/PasteToFill'
import {
  exportPasteHasSeveral,
  parseExportPaste,
  type ExportPaste,
} from './exportPaste'
import { SetupLink } from '@/components/SetupLink'

const OTLP_KINDS = new Set<DataExportKind>([
  'logs_otlp',
  'audit_otlp',
  'traces_otlp',
  'metrics_otlp',
])
const suggestName = (k: DataExportKind) => k.replace('_', '-')

export function CreateDataExportDestinationDialog({
  open,
  onOpenChange,
  initialKind,
}: Readonly<{
  open: boolean
  onOpenChange: (open: boolean) => void
  initialKind?: DataExportKind
}>) {
  const { t } = useTranslation('dataExport')
  const tp = useUntypedNamespaceT('dataExport')
  const [customizeOpen, setCustomizeOpen] = useState(false)
  const storage = useStorageDestinationsOptional()
  const [picked, setPicked] = useState(initialKind !== undefined)
  const setOpen = onOpenChange
  const test = useTestDataExportDestination()
  const [saved, setSaved] = useState<{ id: string; name: string } | null>(null)
  const [testError, setTestError] = useState<string | null>(null)

  function runTest(destination: { id: string; name: string }) {
    setTestError(null)
    test.mutate(destination.id, {
      onSuccess: (res) => {
        if (!res.ok) {
          setTestError(res.error ?? '')
          return
        }
        close()
        toast.add({
          title: t('card.testOk', { name: destination.name }),
          type: 'success',
        })
      },
      onError: (err) => {
        setTestError(err.message)
      },
    })
  }
  const {
    name,
    setName,
    kind,
    setKind,
    endpoint,
    setEndpoint,
    apps,
    setApps,
    level,
    setLevel,
    headers,
    setHeaders,
    hmacKey,
    setHmacKey,
    target,
    setTarget,
    prefix,
    setPrefix,
    interval,
    setInterval,
    backfill,
    setBackfill,
    apiKey,
    setApiKey,
    region,
    setRegion,
    site,
    setSite,
    dataset,
    setDataset,
    username,
    setUsername,
    tenant,
    setTenant,
    index,
    setIndex,
    auth,
    setAuth,
    sink,
    setSink,
    reset,
    submit,
    endpointPlaceholder,
    canSubmit,
    create,
  } = useDataExportDestinationForm((created) => {
    setSaved({ id: created.id, name: created.name })
    runTest(created)
  }, initialKind)
  const targets = storage.data ?? []
  const hasHeaders = !(
    kind === 'logs_syslog' ||
    kind === 'audit_syslog' ||
    kind === 'audit_s3' ||
    kind === 'audit_splunk'
  )
  const headersField = (
    <Field>
      <FieldLabel htmlFor="export-headers">{t('form.headers')}</FieldLabel>
      <Textarea
        id="export-headers"
        value={headers}
        autoComplete="off"
        rows={3}
        onChange={(e) => {
          setHeaders(e.target.value)
        }}
      />
      <FieldDescription>{t('form.headersHint')}</FieldDescription>
    </Field>
  )

  const presets = exportPresetsFor(kind)
  const activePreset = matchExportPreset(kind, { level, interval, backfill })
  function choosePreset(id: string) {
    const p = presets.find((x) => x.id === id)
    if (!p) return
    if (p.level !== undefined) setLevel(p.level)
    if (p.interval !== undefined) setInterval(p.interval)
    if (p.backfill !== undefined) setBackfill(p.backfill)
  }

  function pick(k: DataExportKind) {
    setKind(k)
    if (name === '' || name === suggestName(kind)) setName(suggestName(k))
    setPicked(true)
  }

  function otlpKind(
    signal: 'logs' | 'traces' | 'metrics' | null,
  ): DataExportKind {
    const current = picked && OTLP_KINDS.has(kind) ? kind : null
    if (!signal) return current ?? 'logs_otlp'
    // Audit events are sent as logs, so that tile stays.
    if (signal === 'logs' && current === 'audit_otlp') return current
    return `${signal}_otlp`
  }

  function fillFromPaste(paste: ExportPaste): PasteFilled {
    const before = { kind, name, picked, endpoint, headers, username, apiKey }
    const next =
      paste.type === 'remoteWrite'
        ? 'metrics_remote_write'
        : otlpKind(paste.signal)
    pick(next)
    let filled: string[]
    let note: string | undefined
    if (paste.type === 'otlp') {
      if (paste.endpoint) setEndpoint(paste.endpoint)
      // Headers carry the credential, so old ones never follow a new endpoint.
      setHeaders(paste.headers)
      filled = [
        paste.endpoint && t('form.endpoint'),
        paste.headers && t('paste.headers'),
      ].filter((f): f is string => Boolean(f))
      if (!paste.signal && !(picked && OTLP_KINDS.has(kind)))
        note = t('paste.signal')
    } else {
      setEndpoint(paste.endpoint)
      setUsername(paste.username)
      setApiKey(paste.password)
      filled = [
        t('form.endpoint'),
        paste.username && t('form.username'),
        paste.password && t('form.remoteWriteKey'),
      ].filter((f): f is string => Boolean(f))
      if (paste.passwordFile) note = t('paste.passwordFile')
    }
    return {
      what: t('paste.what', { kind: t(KIND_KEYS[next]) }),
      fields: filled,
      note,
      undo: () => {
        setKind(before.kind)
        setName(before.name)
        setPicked(before.picked)
        setEndpoint(before.endpoint)
        setHeaders(before.headers)
        setUsername(before.username)
        setApiKey(before.apiKey)
      },
    }
  }

  function close() {
    setOpen(false)
    reset()
    setPicked(false)
    setCustomizeOpen(false)
    setSaved(null)
    setTestError(null)
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        if (next) setOpen(true)
        else close()
      }}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        {/* One instance across both steps, so Undo survives the step change. */}
        {saved ? null : (
          <PasteToFill
            secret
            label={t('paste.label')}
            accepts={t('paste.accepts')}
            placeholder="OTEL_EXPORTER_OTLP_ENDPOINT=..."
            parse={parseExportPaste}
            explain={(text) =>
              exportPasteHasSeveral(text) ? t('paste.several') : null
            }
            fill={fillFromPaste}
          />
        )}
        {saved ? (
          <SavedConnectionTest
            error={testError}
            pending={test.isPending}
            labels={{
              testing: t('savedTest.testing', { name: saved.name }),
              failed: t('savedTest.failed', { name: saved.name }),
              retry: t('savedTest.retry'),
              close: t('savedTest.close'),
            }}
            onRetry={() => {
              runTest(saved)
            }}
            onClose={close}
          />
        ) : !picked ? (
          <>
            <ModalHeader>
              <DialogTitle>{t('form.title')}</DialogTitle>
              <DialogDescription>{t('gallery.hint')}</DialogDescription>
            </ModalHeader>
            <DestinationGallery onPick={pick} />
          </>
        ) : (
          <form onSubmit={submit} className="space-y-3">
            <ModalHeader>
              <DialogTitle className="flex items-center gap-2">
                <KindMark kind={kind} />
                {t(KIND_KEYS[kind])}
              </DialogTitle>
              <DialogDescription>{t('form.description')}</DialogDescription>
            </ModalHeader>
            <RecommendFirstShell
              bare
              label={t('form.title')}
              advancedOpen={customizeOpen}
              onAdvancedChange={setCustomizeOpen}
              advancedLabel={tp('form.customize')}
              onSubmit={() => undefined}
              recommended={
                <div className="space-y-3">
                  <Field>
                    <FieldLabel htmlFor="export-name">
                      {t('form.name')}
                    </FieldLabel>
                    <Input
                      id="export-name"
                      value={name}
                      placeholder={t('form.namePlaceholder')}
                      onChange={(e) => {
                        setName(e.target.value)
                      }}
                    />
                  </Field>

                  {kind === 'audit_s3' ? (
                    <>
                      <Field>
                        <FieldLabel htmlFor="export-target">
                          {t('form.storageTarget')}
                        </FieldLabel>
                        <Select
                          value={target}
                          onValueChange={(v) => {
                            if (typeof v === 'string') setTarget(v)
                          }}
                        >
                          <SelectTrigger id="export-target" className="w-full">
                            <SelectValue
                              placeholder={t('form.storageTargetPlaceholder')}
                            />
                          </SelectTrigger>
                          <SelectContent>
                            {targets.map((d) => (
                              <SelectItem key={d.id} value={d.id}>
                                {d.name}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        {targets.length === 0 ? (
                          <FieldDescription>
                            {t('form.storageTargetNone')}{' '}
                            <SetupLink
                              to="/settings/storage"
                              labelKey="addStorage"
                            />
                          </FieldDescription>
                        ) : null}
                      </Field>
                      <Field>
                        <FieldLabel htmlFor="export-prefix">
                          {t('form.prefix')}
                        </FieldLabel>
                        <Input
                          id="export-prefix"
                          value={prefix}
                          placeholder="audit-log"
                          onChange={(e) => {
                            setPrefix(e.target.value)
                          }}
                        />
                      </Field>
                    </>
                  ) : (
                    <Field>
                      <FieldLabel htmlFor="export-endpoint">
                        {t('form.endpoint')}
                      </FieldLabel>
                      <Input
                        id="export-endpoint"
                        value={endpoint}
                        placeholder={endpointPlaceholder}
                        onChange={(e) => {
                          setEndpoint(e.target.value)
                        }}
                      />
                    </Field>
                  )}

                  {kind === 'logs_loki' ? (
                    <Field>
                      <FieldLabel htmlFor="export-tenant">
                        {t('form.tenant')}
                      </FieldLabel>
                      <Input
                        id="export-tenant"
                        autoComplete="off"
                        value={tenant}
                        onChange={(e) => {
                          setTenant(e.target.value)
                        }}
                      />
                    </Field>
                  ) : null}

                  {kind === 'logs_opensearch' ? (
                    <OpenSearchFields
                      values={{ index, auth, username, apiKey }}
                      onChange={(next) => {
                        if (next.index !== undefined) setIndex(next.index)
                        if (next.auth !== undefined) setAuth(next.auth)
                        if (next.username !== undefined)
                          setUsername(next.username)
                        if (next.apiKey !== undefined) setApiKey(next.apiKey)
                      }}
                    />
                  ) : null}

                  {isVendorKind(kind) ? (
                    <VendorFields
                      kind={kind}
                      values={{ apiKey, region, site, dataset }}
                      onChange={(next) => {
                        if (next.apiKey !== undefined) setApiKey(next.apiKey)
                        if (next.region !== undefined) setRegion(next.region)
                        if (next.site !== undefined) setSite(next.site)
                        if (next.dataset !== undefined) setDataset(next.dataset)
                      }}
                    />
                  ) : null}

                  {isAuditStreamKind(kind) ? (
                    <AuditSinkFields
                      kind={kind}
                      values={sink}
                      onChange={(next) => {
                        setSink((cur) => ({ ...cur, ...next }))
                      }}
                    />
                  ) : null}

                  {kind === 'metrics_remote_write' ? (
                    <>
                      <Field>
                        <FieldLabel htmlFor="export-rw-user">
                          {t('form.username')}
                        </FieldLabel>
                        <Input
                          id="export-rw-user"
                          autoComplete="off"
                          value={username}
                          onChange={(e) => {
                            setUsername(e.target.value)
                          }}
                        />
                      </Field>
                      <Field>
                        <FieldLabel htmlFor="export-rw-key">
                          {t('form.remoteWriteKey')}
                        </FieldLabel>
                        <Input
                          id="export-rw-key"
                          type="password"
                          autoComplete="off"
                          value={apiKey}
                          onChange={(e) => {
                            setApiKey(e.target.value)
                          }}
                        />
                        <FieldDescription>
                          {t('form.remoteWriteKeyHint')}
                        </FieldDescription>
                      </Field>
                    </>
                  ) : null}

                  {OTLP_KINDS.has(kind) ? headersField : null}

                  {presets.length > 0 ? (
                    <PresetCards
                      ariaLabel={tp('presets.label')}
                      value={activePreset ?? ''}
                      onChange={choosePreset}
                      className="grid-cols-1 sm:grid-cols-3 lg:grid-cols-3"
                      cards={presets.map((p) => ({
                        id: p.id,
                        label: tp(`presets.${p.id}.label`),
                        caption: tp(`presets.${p.id}.caption`),
                      }))}
                    />
                  ) : null}
                </div>
              }
              advanced={
                <div className="space-y-3">
                  {hasAppFilter(kind) ? (
                    <Field>
                      <FieldLabel htmlFor="export-apps">
                        {t('form.apps')}
                      </FieldLabel>
                      <Input
                        id="export-apps"
                        value={apps}
                        placeholder="web, api"
                        onChange={(e) => {
                          setApps(e.target.value)
                        }}
                      />
                    </Field>
                  ) : null}
                  {isLogKind(kind) ? (
                    <Field>
                      <FieldLabel htmlFor="export-level">
                        {t('form.minLevel')}
                      </FieldLabel>
                      <Select
                        value={level}
                        onValueChange={(v) => {
                          if (typeof v === 'string') setLevel(v)
                        }}
                      >
                        <SelectTrigger id="export-level" className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {LEVELS.map((l) => (
                            <SelectItem key={l} value={l}>
                              {t(LEVEL_KEYS[l])}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </Field>
                  ) : null}
                  {!OTLP_KINDS.has(kind) && hasHeaders ? headersField : null}
                  {kind === 'audit_webhook' ? (
                    <Field>
                      <FieldLabel htmlFor="export-hmac">
                        {t('form.hmacKey')}
                      </FieldLabel>
                      <Input
                        id="export-hmac"
                        type="password"
                        autoComplete="off"
                        value={hmacKey}
                        onChange={(e) => {
                          setHmacKey(e.target.value)
                        }}
                      />
                      <FieldDescription>{t('form.hmacHint')}</FieldDescription>
                    </Field>
                  ) : null}
                  {isMetricsKind(kind) ? (
                    <Field>
                      <FieldLabel htmlFor="export-interval">
                        {t('form.interval')}
                      </FieldLabel>
                      <Input
                        id="export-interval"
                        type="number"
                        min={10}
                        max={3600}
                        value={interval}
                        placeholder="60"
                        onChange={(e) => {
                          setInterval(e.target.value)
                        }}
                      />
                    </Field>
                  ) : null}
                  {kind === 'audit_s3' ||
                  kind === 'audit_webhook' ||
                  isAuditStreamKind(kind) ? (
                    <label className="flex items-center gap-2 text-sm text-foreground">
                      <Switch
                        checked={backfill}
                        onCheckedChange={setBackfill}
                      />
                      {t('form.backfill')}
                    </label>
                  ) : null}
                </div>
              }
            />

            {create.isError ? (
              <Alert variant="destructive">
                <AlertDescription>{create.error.message}</AlertDescription>
              </Alert>
            ) : null}

            <ModalFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setPicked(false)
                }}
              >
                <ArrowLeftGlassIcon className="size-5" aria-hidden="true" />
                {t('form.back')}
              </Button>
              <Button type="submit" disabled={!canSubmit || create.isPending}>
                {create.isPending ? t('form.submitting') : t('form.submit')}
              </Button>
            </ModalFooter>
          </form>
        )}
      </div>
    </ModalShell>
  )
}
