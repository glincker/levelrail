import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Progress } from '@/components/ui/progress'
import {
  useApplyPlatformImport,
  useDiscoverPlatformImport,
  useUndoPlatformImport,
  type ImportJournalRecord,
  type ImportUndoItem,
  type ImportPlatform,
  type PlatformImportReport,
  type PlatformImportRequest,
} from '../queries/platformImport'
import { PlatformImportReportList } from './PlatformImportReportList'
import {
  PlatformImportExtras,
  PlatformImportExtrasToggles,
} from './PlatformImportExtras'
import {
  defaultExtrasToggles,
  hasExtras,
  type ExtrasToggles,
} from '../lib/platformImportExtras'
import { isSelectable, itemKey } from '../lib/platformImport'
import { HerokuUploadImport } from './HerokuUploadImport'
import {
  ImportCloudAccountField,
  ImportPasteField,
} from './PlatformImportSourceFields'
import { IMPORT_SOURCES, importSource } from '../lib/platformImportSources'

type Step = 'connect' | 'review' | 'done'

// Three steps: connect (source URL and credential), review (the dry-run
// report with a checkbox per app and database), done (what was created).
// The source token lives only in this component's state, is sent in the
// request body of each step, and is cleared as soon as the import is
// applied or the form is reset. Nothing is cached or persisted.
export function PlatformImportCard({
  initialPlatform = 'coolify',
}: {
  initialPlatform?: ImportPlatform
}) {
  const { t } = useTranslation('migration')
  const errorMessage = (err: unknown): string =>
    err instanceof Error ? err.message : t('platformImport.requestFailed')
  const [step, setStep] = useState<Step>('connect')
  const [platform, setPlatform] = useState<ImportPlatform>(initialPlatform)
  const [url, setUrl] = useState('')
  const [token, setToken] = useState('')
  const [teamId, setTeamId] = useState('')
  const [accountId, setAccountId] = useState('')
  const [snapshot, setSnapshot] = useState('')
  // Without a token the config upload is the recommended way to move a Heroku app.
  const [herokuUpload, setHerokuUpload] = useState(true)
  const [insecure, setInsecure] = useState(false)
  const [allowPrivate, setAllowPrivate] = useState(false)
  const [skipTaken, setSkipTaken] = useState(false)
  const [report, setReport] = useState<PlatformImportReport | null>(null)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [extras, setExtras] = useState<ExtrasToggles>(defaultExtrasToggles)
  // The journal of what apply created lives only in this state, so undo works until the page closes.
  const [journal, setJournal] = useState<ImportJournalRecord[]>([])
  const [undone, setUndone] = useState<ImportUndoItem[] | null>(null)
  const [confirmUndo, setConfirmUndo] = useState(false)
  const discover = useDiscoverPlatformImport()
  const apply = useApplyPlatformImport()
  const undo = useUndoPlatformImport()

  const source = importSource(platform)
  const tokenLabel = source.tokenKey
    ? t(`platformImport.${source.tokenKey}`)
    : undefined
  const account = platform === 'digitalocean' ? accountId : ''
  const typedSource = !source.paste && account === ''

  function baseRequest(): PlatformImportRequest {
    return {
      platform,
      url: typedSource ? url.trim() : '',
      token: typedSource ? token : '',
      cloud_account_id: account || undefined,
      snapshot: source.paste ? snapshot : undefined,
      insecure_tls: insecure || undefined,
      allow_private: allowPrivate || undefined,
      collision: skipTaken ? 'skip' : 'suffix',
      team_id:
        platform === 'vercel' || platform === 'fly'
          ? teamId.trim() || undefined
          : undefined,
    }
  }

  function reset() {
    setToken('')
    setSnapshot('')
    setReport(null)
    setSelected(new Set())
    setExtras(defaultExtrasToggles)
    setJournal([])
    setUndone(null)
    setConfirmUndo(false)
    discover.reset()
    apply.reset()
    undo.reset()
    setStep('connect')
  }

  function onDiscover(e: FormEvent) {
    e.preventDefault()
    discover.mutate(baseRequest(), {
      onSuccess: (r) => {
        setReport(r)
        setSelected(new Set(r.items.filter(isSelectable).map(itemKey)))
        setStep('review')
      },
    })
  }

  function onApply() {
    if (!report) return
    const only = report.items
      .filter((i) => selected.has(itemKey(i)))
      .map((i) => i.source_id)
    apply.mutate(
      {
        ...baseRequest(),
        only,
        // An empty only list means every app, so an extras-only run says so explicitly.
        extras_only: only.length === 0 || undefined,
        import_extras: hasExtras(report) || undefined,
        include_credentials: extras.includeCredentials || undefined,
        enable_backup_schedules: extras.enableSchedules || undefined,
        backup_schedule_target_id: extras.backupTargetId || undefined,
        enable_imported_channels: extras.enableChannels || undefined,
      },
      {
        onSuccess: (r) => {
          setReport(r)
          setJournal(r.journal ?? [])
          setToken('')
          setSnapshot('')
          setStep('done')
        },
      },
    )
  }

  function onUndo() {
    setConfirmUndo(false)
    undo.mutate(journal, {
      onSuccess: (items) => {
        setUndone(items)
        setJournal([])
      },
    })
  }

  function toggle(key: string, next: boolean) {
    setSelected((prev) => {
      const copy = new Set(prev)
      if (next) copy.add(key)
      else copy.delete(key)
      return copy
    })
  }

  if (step === 'done' && report) {
    const failed = report.counts.failed ?? 0
    return (
      <Card>
        <CardHeader>
          <CardTitle>{t('platformImport.summaryTitle')}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <p className="text-sm text-muted-foreground">
            {t('platformImport.summaryCounts', {
              created: report.counts.created ?? 0,
              failed,
              already: report.counts['already-imported'] ?? 0,
            })}
            {failed > 0 ? ` ${t('platformImport.retryHint')}` : ''}
          </p>
          {report.notes?.map((n) => (
            <Banner
              key={n}
              variant="warning"
              title={t('platformImport.dataNotMigrated')}
            >
              {n}
            </Banner>
          ))}
          <PlatformImportReportList items={report.items} />
          {hasExtras(report) ? <PlatformImportExtras report={report} /> : null}
          {undone ? (
            <ul className="space-y-0.5 text-sm text-muted-foreground">
              {undone.map((u) => (
                <li key={`${u.kind}-${u.name}`}>
                  {t('platformImport.extras.undoItem', {
                    name: u.name,
                    action: t(`platformImport.extras.undo.${u.action}`),
                  })}
                  {u.reason ? `: ${u.reason}` : ''}
                </li>
              ))}
            </ul>
          ) : null}
          {undo.isError ? (
            <Banner
              variant="critical"
              title={t('platformImport.extras.undoFailed')}
            >
              {errorMessage(undo.error)}
            </Banner>
          ) : null}
          <div className="flex flex-wrap gap-2">
            {hasExtras(report) ? (
              <Button
                variant="outline"
                onClick={() => setConfirmUndo(true)}
                disabled={journal.length === 0 || undo.isPending}
              >
                {t('platformImport.extras.undoButton', {
                  count: journal.length,
                })}
              </Button>
            ) : null}
            <Button variant="outline" onClick={reset}>
              {t('platformImport.another')}
            </Button>
          </div>
          <ConfirmDialog
            open={confirmUndo}
            onOpenChange={setConfirmUndo}
            title={t('platformImport.extras.undoConfirmTitle')}
            description={t('platformImport.extras.undoConfirmDescription')}
            consequences={journal.map((j) => `${j.kind}: ${j.name}`)}
            confirmLabel={t('platformImport.extras.undoButton', {
              count: journal.length,
            })}
            tone="destructive"
            onConfirm={onUndo}
          />
        </CardContent>
      </Card>
    )
  }

  if (step === 'review' && report) {
    const applying = apply.isPending
    return (
      <Card>
        <CardHeader>
          <CardTitle>{t('platformImport.reviewTitle')}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          {report.items.length === 0 && !hasExtras(report) ? (
            <p className="text-sm text-muted-foreground">
              {t('platformImport.nothingFound')}
            </p>
          ) : report.items.length === 0 ? null : (
            <PlatformImportReportList
              items={report.items}
              selected={selected}
              onToggle={toggle}
            />
          )}
          {report.notes?.map((n) => (
            <Banner
              key={n}
              variant="warning"
              title={t('platformImport.dataNotMigrated')}
            >
              {n}
            </Banner>
          ))}
          {hasExtras(report) ? (
            <>
              <PlatformImportExtras report={report} />
              <PlatformImportExtrasToggles
                value={extras}
                onChange={setExtras}
                showTargetPicker={(report.backups?.schedules.length ?? 0) > 0}
              />
            </>
          ) : null}
          {apply.isError ? (
            <Banner variant="critical" title={t('platformImport.importFailed')}>
              {errorMessage(apply.error)}
            </Banner>
          ) : null}
          {applying ? (
            <Progress value={null} aria-label={t('platformImport.importing')} />
          ) : null}
          <div className="flex gap-2">
            <Button
              onClick={onApply}
              disabled={applying || (selected.size === 0 && !hasExtras(report))}
            >
              {applying
                ? t('platformImport.importing')
                : selected.size === 0 && hasExtras(report)
                  ? t('platformImport.extras.importOnly')
                  : t('platformImport.importSelected', {
                      count: selected.size,
                    })}
            </Button>
            <Button variant="outline" onClick={reset} disabled={applying}>
              {t('platformImport.back')}
            </Button>
          </div>
        </CardContent>
      </Card>
    )
  }

  if (platform === 'heroku' && herokuUpload && token === '') {
    return <HerokuUploadImport onUseToken={() => setHerokuUpload(false)} />
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('platformImport.connectTitle')}</CardTitle>
      </CardHeader>
      <CardContent>
        <form onSubmit={onDiscover} className="space-y-4">
          <p className="text-sm text-muted-foreground">
            {t('platformImport.connectIntro')}
          </p>
          <div className="space-y-1.5">
            <Label>{t('platformImport.platform')}</Label>
            <div
              className="flex flex-wrap gap-2"
              role="group"
              aria-label={t('platformImport.platform')}
            >
              {IMPORT_SOURCES.map((p) => (
                <Button
                  key={p.id}
                  type="button"
                  variant={platform === p.id ? 'default' : 'outline'}
                  aria-pressed={platform === p.id}
                  onClick={() => {
                    setPlatform(p.id)
                    setHerokuUpload(true)
                  }}
                >
                  {p.label}
                </Button>
              ))}
            </div>
          </div>
          {platform === 'digitalocean' ? (
            <ImportCloudAccountField
              value={accountId}
              onChange={setAccountId}
            />
          ) : null}
          {source.paste ? (
            <ImportPasteField
              source={source}
              value={snapshot}
              onChange={setSnapshot}
            />
          ) : null}
          {typedSource ? (
            <>
              <div className="space-y-1.5">
                <Label htmlFor="import-url">
                  {t('platformImport.sourceUrl')}
                </Label>
                <Input
                  id="import-url"
                  type="url"
                  required={!source.urlOptional}
                  placeholder={
                    source.urlPlaceholderKey
                      ? t(`platformImport.${source.urlPlaceholderKey}`)
                      : 'https://coolify.example.com'
                  }
                  value={url}
                  onChange={(e) => setUrl(e.target.value)}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="import-token">{tokenLabel}</Label>
                <Input
                  id="import-token"
                  type="password"
                  autoComplete="off"
                  required
                  value={token}
                  onChange={(e) => setToken(e.target.value)}
                />
              </div>
            </>
          ) : null}
          {(platform === 'vercel' || platform === 'fly') && (
            <div className="space-y-1.5">
              <Label htmlFor="import-team">
                {platform === 'fly'
                  ? t('platformImport.orgSlug')
                  : t('platformImport.teamId')}
              </Label>
              <Input
                id="import-team"
                autoComplete="off"
                placeholder={
                  platform === 'fly'
                    ? 'personal'
                    : t('platformImport.teamIdPlaceholder')
                }
                value={teamId}
                onChange={(e) => setTeamId(e.target.value)}
              />
            </div>
          )}
          <div className="space-y-2">
            <Label className="flex items-center gap-2 font-normal">
              <Checkbox
                aria-label={t('platformImport.skipTakenLabel')}
                checked={skipTaken}
                onCheckedChange={(v) => setSkipTaken(v === true)}
              />
              {t('platformImport.skipTaken')}
            </Label>
            <Label className="flex items-center gap-2 font-normal">
              <Checkbox
                aria-label={t('platformImport.privateLabel')}
                checked={allowPrivate}
                onCheckedChange={(v) => setAllowPrivate(v === true)}
              />
              {t('platformImport.private')}
            </Label>
            <Label className="flex items-center gap-2 font-normal">
              <Checkbox
                aria-label={t('platformImport.insecureLabel')}
                checked={insecure}
                onCheckedChange={(v) => setInsecure(v === true)}
              />
              {t('platformImport.insecure')}
            </Label>
          </div>
          {discover.isError ? (
            <Banner variant="critical" title={t('platformImport.readFailed')}>
              {errorMessage(discover.error)}
            </Banner>
          ) : null}
          <div className="flex flex-wrap gap-2">
            <Button type="submit" disabled={discover.isPending}>
              {discover.isPending
                ? t('platformImport.reading')
                : t('platformImport.discover')}
            </Button>
            {platform === 'heroku' ? (
              <Button
                type="button"
                variant="ghost"
                onClick={() => {
                  setToken('')
                  setHerokuUpload(true)
                }}
              >
                {t('platformImport.uploadInstead')}
              </Button>
            ) : null}
          </div>
        </form>
      </CardContent>
    </Card>
  )
}
