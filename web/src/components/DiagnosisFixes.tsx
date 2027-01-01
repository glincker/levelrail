import { LoadError } from '@/components/LoadError'
import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { WrenchGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast'
import { StatusPill, Timeline } from '@/components/kit'
import { PlatformRebuild } from './PlatformRebuild'
import { VolumeOwnerFix } from './VolumeOwnerFix'
import { AppKeyFix } from './diagnosis/AppKeyFix'
import { ImagePullFix } from './diagnosis/ImagePullFix'
import { PoolerFix } from './diagnosis/PoolerFix'
import { VolumeMountFix } from './diagnosis/VolumeMountFix'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import type { AppChange } from '../queries/appChanges'
import { toTimelineItems } from './recentChangesItems'
import {
  connectionEnvVar,
  envBinding,
  formatChangeValue,
} from '../lib/diagnosisFix'
import { useConnectableDatabases } from '../queries/appConnections'
import { appDetailQueryOptions } from '../queries/apps'
import {
  useApplyDiagnosisFix,
  useConnectDatabaseFix,
  useDiagnosis,
} from '../queries/diagnosis'
import type { DiagnosisCause, DiagnosisFix } from '../types/diagnosis'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Typed causes from the deterministic diagnosis, each with evidence and
// fixes. A fix is previewed as a field diff and applied through the normal
// app update, so the caller's own permissions and the audit log apply.
export function DiagnosisFixes({
  appName,
  deployId,
  hide,
}: {
  appName: string
  deployId?: string
  /** Cause codes the surrounding card already offers its own button for. */
  hide?: string[]
}) {
  const diagnosis = useDiagnosis(appName, deployId, true)
  const { data } = diagnosis
  const causes = (data?.causes ?? []).filter((c) => !hide?.includes(c.code))
  const changes = data?.recent_changes?.changes ?? []
  if (diagnosis.isError && !data) {
    return (
      <LoadError
        error={diagnosis.error}
        onRetry={() => void diagnosis.refetch()}
      />
    )
  }
  if (causes.length === 0 && changes.length === 0) {
    return null
  }
  return (
    <div className="space-y-3" data-testid="diagnosis-causes">
      {causes.map((cause) => (
        <CauseCard
          key={cause.code}
          appName={appName}
          deployId={deployId}
          cause={cause}
        />
      ))}
      {changes.length > 0 ? <ChangesBefore changes={changes} /> : null}
    </div>
  )
}

function ChangesBefore({ changes }: { changes: AppChange[] }) {
  const t = useUntypedNamespaceT('connectSetup')
  const likely = (
    <StatusPill tone="warning" size="sm" label={t('deployCause.likely')} />
  )
  return (
    <div data-testid="diagnosis-changes">
      <h3 className="mb-2 text-xs font-semibold text-foreground">
        {t('deployCause.changes')}
      </h3>
      <Timeline items={toTimelineItems(changes, likely)} emptyLabel="" />
    </div>
  )
}

function CauseCard({
  appName,
  deployId,
  cause,
}: {
  appName: string
  deployId?: string
  cause: DiagnosisCause
}) {
  const { t } = useTranslation('fixit')
  const fixes = (
    <ul className="mt-3 space-y-2">
      {cause.fixes.map((fix) => (
        <li key={fix.n}>
          <FixRow appName={appName} deployId={deployId} fix={fix} />
        </li>
      ))}
      {cause.code === 'IMAGE_PULL_FAILED' ? (
        <li>
          <ImagePullFix appName={appName} />
        </li>
      ) : null}
      {cause.code === 'DATABASE_TOO_MANY_CONNECTIONS' ? (
        <li>
          <PoolerFix appName={appName} />
        </li>
      ) : null}
      {cause.code === 'READ_ONLY_FILESYSTEM' ? (
        <li>
          <VolumeMountFix appName={appName} fixes={cause.fixes} />
        </li>
      ) : null}
      {cause.code === 'APP_KEY_MISSING' ? (
        <li>
          <AppKeyFix appName={appName} fixes={cause.fixes} />
        </li>
      ) : null}
      {cause.code === 'BUILD_OUT_OF_DISK' ? (
        <li>
          <FreeSpaceLink />
        </li>
      ) : null}
      {cause.code === 'PACKAGE_LOGIN_REFUSED' ? (
        <li>
          <PackageRegistriesLink />
        </li>
      ) : null}
      {cause.code === 'NETWORK_REFUSED' ? (
        <li>
          <EditComposeLink appName={appName} />
        </li>
      ) : null}
      {cause.code === 'PERMISSION_DENIED' ? (
        <li>
          <VolumeOwnerFix appName={appName} />
        </li>
      ) : null}
      {cause.code === 'EXEC_FORMAT_ERROR' ? (
        <li>
          <PlatformRebuild appName={appName} />
        </li>
      ) : null}
    </ul>
  )
  return (
    <div className="rounded-lg border border-border p-3 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <p className="font-medium text-foreground">{cause.title}</p>
        <Badge
          variant={cause.confidence === 'high' ? 'destructive' : 'warning'}
        >
          {cause.confidence === 'high'
            ? t('causeUi.high')
            : t('causeUi.possible')}
        </Badge>
      </div>
      <p className="mt-1 text-muted-foreground">{cause.explanation}</p>
      {cause.evidence.length > 0 ? (
        <ul className="mt-2 space-y-1">
          {cause.evidence.map((e, i) => (
            <li
              key={`${e.source}-${i}`}
              className="truncate font-mono text-xs text-muted-foreground"
            >
              <ClipReveal text={e.excerpt} />
              {e.source === 'logs' ? '[logs] ' : null}
              {e.excerpt}
            </li>
          ))}
        </ul>
      ) : null}
      {fixes}
    </div>
  )
}

const URL_RE = /(https?:\/\/[^\s)]+)/g

// Renders a fix hint with real links, so a terms URL can be read before applying.
function Hint({ text }: { text: string }) {
  return (
    <p className="text-xs text-muted-foreground">
      {text.split(URL_RE).map((part, i) =>
        i % 2 === 1 ? (
          <a
            key={`${part}-${i}`}
            href={part}
            target="_blank"
            rel="noreferrer"
            className="break-all text-foreground underline"
          >
            {part}
          </a>
        ) : (
          part
        ),
      )}
    </p>
  )
}

function FreeSpaceLink() {
  const { t } = useTranslation('fixit')
  return (
    <Button
      variant="outline"
      size="sm"
      nativeButton={false}
      render={<Link to="/settings/cleanup" search={{ tab: 'disk' }} />}
    >
      {t('connect.freeSpace')}
    </Button>
  )
}

function PackageRegistriesLink() {
  const { t } = useTranslation('fixit')
  return (
    <Button
      variant="outline"
      size="sm"
      nativeButton={false}
      render={
        <Link to="/settings/registry-credentials" hash="package-registries" />
      }
    >
      {t('connect.packageRegistries')}
    </Button>
  )
}

// The compose file editor lives on the services tab.
function EditComposeLink({ appName }: { appName: string }) {
  const { t } = useTranslation('fixit')
  return (
    <Button
      variant="outline"
      size="sm"
      nativeButton={false}
      render={<Link to="/apps/$name/services" params={{ name: appName }} />}
    >
      {t('connect.editCompose')}
    </Button>
  )
}

function ConnectRow({
  appName,
  fix,
  envVar,
}: {
  appName: string
  fix: DiagnosisFix
  envVar: string
}) {
  const { t } = useTranslation('fixit')
  const [open, setOpen] = useState(false)
  return (
    <div className="rounded bg-muted/50 px-2 py-1.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-foreground">{fix.label}</p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          aria-expanded={open}
          onClick={() => setOpen((v) => !v)}
        >
          {t('connect.open')}
        </Button>
      </div>
      {fix.hint ? <Hint text={fix.hint} /> : null}
      {open ? (
        <ConnectForm
          appName={appName}
          envVar={envVar}
          onDone={() => setOpen(false)}
        />
      ) : null}
    </div>
  )
}

function ConnectForm({
  appName,
  envVar,
  onDone,
}: {
  appName: string
  envVar: string
  onDone: () => void
}) {
  const { t } = useTranslation('fixit')
  const [database, setDatabase] = useState('')
  const [redeploy, setRedeploy] = useState(true)
  const redeployId = useId()
  const databases = useConnectableDatabases(appName)
  const app = useQuery(appDetailQueryOptions(appName))
  const connect = useConnectDatabaseFix(appName)

  if (databases.isError || app.isError) {
    return (
      <p className="mt-2 text-xs text-destructive">
        {(databases.error ?? app.error)?.message}
      </p>
    )
  }
  if (!databases.data || !app.data) {
    return <p className="mt-2 text-xs">{t('connect.loading')}</p>
  }
  if (databases.data.length === 0) {
    return <p className="mt-2 text-xs">{t('connect.none')}</p>
  }
  const shown = envBinding(app.data, envVar)
  const onConnect = () => {
    connect.mutate(
      { database, envVar, shown, redeploy },
      {
        onSuccess: () => {
          toast.add({ title: t('connect.done'), type: 'success' })
          onDone()
        },
        onError: (error) => toast.add({ title: error.message, type: 'error' }),
      },
    )
  }
  return (
    <div className="mt-2 space-y-2">
      <NativeSelect
        aria-label={t('connect.database')}
        value={database}
        onChange={(e) => setDatabase(e.target.value)}
      >
        <option value="">{t('connect.choose')}</option>
        {databases.data.map((d) => (
          <option key={d.name} value={d.name}>
            {d.name} ({d.engine})
          </option>
        ))}
      </NativeSelect>
      <p className="break-all text-xs text-muted-foreground">
        {shown.kind === 'none'
          ? t('connect.adds', { envVar })
          : shown.kind === 'secret'
            ? t('connect.replacesSecret', { envVar })
            : shown.kind === 'hidden'
              ? t('connect.replacesHidden', { envVar })
              : t(
                  shown.kind === 'database'
                    ? 'connect.replacesDatabase'
                    : 'connect.replacesValue',
                  { envVar, value: shown.value },
                )}
      </p>
      <label
        htmlFor={redeployId}
        className="flex items-center gap-2 text-xs text-foreground"
      >
        <Checkbox
          id={redeployId}
          checked={redeploy}
          onCheckedChange={(v) => setRedeploy(v === true)}
        />
        {t('connect.redeploy')}
      </label>
      <Button
        type="button"
        size="sm"
        disabled={!database || connect.isPending}
        onClick={onConnect}
      >
        {connect.isPending ? t('connect.connecting') : t('connect.confirm')}
      </Button>
    </div>
  )
}

function FixRow({
  appName,
  deployId,
  fix,
}: {
  appName: string
  deployId?: string
  fix: DiagnosisFix
}) {
  const { t } = useTranslation('fixit')
  const [open, setOpen] = useState(false)
  // A server suggestion starts in the field, where it can be edited before applying.
  const [inputs, setInputs] = useState<Record<string, string>>(() =>
    Object.fromEntries(
      fix.changes
        .filter((c) => c.needs_input && c.to)
        .map((c) => [c.field, c.to]),
    ),
  )
  const [redeploy, setRedeploy] = useState(true)
  const redeployId = useId()
  const apply = useApplyDiagnosisFix(appName, deployId)

  const connectEnv = connectionEnvVar(fix.changes)
  if (connectEnv) {
    return <ConnectRow appName={appName} fix={fix} envVar={connectEnv} />
  }

  if (fix.kind === 'manual') {
    return (
      <div className="rounded bg-muted/50 px-2 py-1.5">
        <p className="text-foreground">{fix.label}</p>
        {fix.hint ? <Hint text={fix.hint} /> : null}
      </div>
    )
  }

  const missingInput = fix.changes.some(
    (c) => c.needs_input && !(inputs[c.field] ?? '').trim(),
  )
  const onApply = () => {
    apply.mutate(
      { fix, inputs, redeploy: redeploy && Boolean(fix.redeploy) },
      {
        onSuccess: () => {
          toast.add({ title: t('causeUi.applied'), type: 'success' })
          setOpen(false)
        },
        onError: (error) => toast.add({ title: error.message, type: 'error' }),
      },
    )
  }

  return (
    <div className="rounded bg-muted/50 px-2 py-1.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-foreground">{fix.label}</p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          aria-expanded={open}
          onClick={() => setOpen((v) => !v)}
        >
          <WrenchGlassIcon size="1.4em" aria-hidden="true" />
          {open ? t('causeUi.hide') : t('causeUi.preview')}
        </Button>
      </div>
      {fix.hint ? <Hint text={fix.hint} /> : null}
      {open ? (
        <div className="mt-2 space-y-2">
          {fix.changes.map((c) => (
            <div key={c.field} className="space-y-1">
              <p className="break-all font-mono text-xs text-foreground">
                {c.field}
              </p>
              {c.needs_input ? (
                <Input
                  aria-label={t('causeUi.valueFor', { field: c.field })}
                  placeholder={t('causeUi.value')}
                  value={inputs[c.field] ?? ''}
                  onChange={(e) =>
                    setInputs((prev) => ({
                      ...prev,
                      [c.field]: e.target.value,
                    }))
                  }
                />
              ) : (
                <p className="break-all font-mono text-xs text-muted-foreground">
                  {formatChangeValue(c.field, c.from)} {'->'}{' '}
                  {formatChangeValue(c.field, c.to)}
                </p>
              )}
            </div>
          ))}
          {fix.redeploy ? (
            <label
              htmlFor={redeployId}
              className="flex items-center gap-2 text-xs text-foreground"
            >
              <Checkbox
                id={redeployId}
                checked={redeploy}
                onCheckedChange={(v) => setRedeploy(v === true)}
              />
              {t('causeUi.redeploy')}
            </label>
          ) : null}
          <Button
            type="button"
            size="sm"
            disabled={apply.isPending || missingInput}
            onClick={onApply}
          >
            {apply.isPending ? t('causeUi.applying') : t('causeUi.apply')}
          </Button>
        </div>
      ) : null}
    </div>
  )
}
