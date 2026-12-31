import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  ComputerGlassIcon,
  ExternalLinkGlassIcon,
  GitBranchGlassIcon,
  LoaderGlassIcon,
  PlusGlassIcon,
  TrashGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { CopyButton } from '@/components/ui/copy-button'
import { EmptyState } from '@/components/ui/empty-state'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { StatusBadge } from '@/components/ui/status-badge'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { RelativeTime } from './kit'
import {
  useBranchDeploys,
  useDeleteBranchDeploy,
  useSetBranchDeploySettings,
} from '../queries/branchDeploys'
import type {
  BranchDatabaseStrategy,
  BranchDeploy,
  BranchDeployMode,
  BranchDeployStatus,
} from '../types/branchDeploy'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useCanDeploy } from '../hooks/useCanDeploy'
import { PreviewLogsLink } from './PreviewLogsLink'

// Zip packing and the upload form load when the dialog is opened.
const NewPreviewDialog = lazy(() => import('./NewPreviewDialog'))

const SHORT_SHA_LENGTH = 8

const LOCAL_PREVIEW_COMMAND = 'levelrail-cli deploy --preview'

const STATUS_ICON: Record<BranchDeployStatus, UiIcon> = {
  deploying: LoaderGlassIcon,
  active: CircleCheckGlassIcon,
  failed: CircleAlertGlassIcon,
}

const STATUS_TONE: Record<
  BranchDeployStatus,
  'neutral' | 'success' | 'danger'
> = {
  deploying: 'neutral',
  active: 'success',
  failed: 'danger',
}

const MODES: BranchDeployMode[] = ['off', 'all', 'patterns']

const DATABASE_STRATEGIES: BranchDatabaseStrategy[] = ['none', 'fresh', 'seed']

function splitPatterns(text: string): string[] {
  return text
    .split(/[\n,]/)
    .map((p) => p.trim())
    .filter((p) => p !== '')
}

function BranchDeployRow({
  deploy,
  onDelete,
  deleting,
}: {
  deploy: BranchDeploy
  onDelete: (slug: string, close: () => void) => void
  deleting: boolean
}) {
  const { t } = useTranslation('branchDeploys')
  const local = deploy.source === 'local'
  const SourceIcon = local ? ComputerGlassIcon : GitBranchGlassIcon
  return (
    <li className="flex flex-wrap items-start justify-between gap-3 py-3">
      <div className="min-w-0 space-y-1">
        <div className="flex flex-wrap items-center gap-2">
          <SourceIcon
            className="size-5 text-muted-foreground"
            aria-hidden="true"
          />
          <TruncatedText
            as="span"
            text={deploy.branch}
            className="truncate font-mono text-sm"
          />
          <StatusBadge
            tone={STATUS_TONE[deploy.status]}
            icon={STATUS_ICON[deploy.status]}
            label={t(`status.${deploy.status}`)}
          />
        </div>
        <p className="truncate text-xs text-muted-foreground">
          <span className={local ? undefined : 'font-mono'}>
            {local
              ? `${t('list.local')}.`
              : deploy.head_sha.slice(0, SHORT_SHA_LENGTH)}
          </span>
          {deploy.head_message ? ` ${deploy.head_message}` : ''}
        </p>
        {deploy.url ? (
          <TruncatedText
            as="p"
            text={deploy.url}
            className="truncate font-mono text-xs"
          />
        ) : (
          <p className="text-xs text-muted-foreground">{t('list.noUrl')}</p>
        )}
        {deploy.status === 'failed' && deploy.status_reason ? (
          <p className="text-xs text-destructive">{deploy.status_reason}</p>
        ) : null}
        {deploy.status === 'active' && deploy.status_reason ? (
          <p className="text-xs text-muted-foreground">
            {deploy.status_reason}
          </p>
        ) : null}
        {deploy.databases?.map((d) => (
          <div key={d.source_key} className="text-xs text-muted-foreground">
            {t('list.database')}{' '}
            <span className="font-mono">{d.database_name}</span> ({d.engine})
            {d.status_reason ? (
              <p className="text-destructive">{d.status_reason}</p>
            ) : null}
          </div>
        ))}
        {deploy.expires_at ? (
          <p className="text-xs text-muted-foreground">
            {local ? t('list.expiresLocal') : t('list.expires')}{' '}
            <RelativeTime at={deploy.expires_at} live />
          </p>
        ) : null}
      </div>
      <div className="flex items-center gap-2">
        <PreviewLogsLink
          previewApp={deploy.deploy_app_id}
          failed={deploy.status === 'failed'}
        />
        {deploy.url ? (
          <Button
            size="sm"
            variant="outline"
            nativeButton={false}
            aria-label={t('list.openLabel', { branch: deploy.branch })}
            render={<a href={deploy.url} target="_blank" rel="noreferrer" />}
          >
            <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
            {t('list.open')}
          </Button>
        ) : null}
        <ConfirmAction
          title={t('deleteDialog.title', { branch: deploy.branch })}
          description={
            local
              ? t('deleteDialog.descriptionLocal')
              : t('deleteDialog.description')
          }
          consequences={[
            t('deleteDialog.consequence'),
            ...(deploy.databases?.length
              ? [t('deleteDialog.consequenceDatabase')]
              : deploy.databases_unknown
                ? [t('deleteDialog.databasesUnknown')]
                : []),
          ]}
          confirmLabel={t('deleteDialog.confirm')}
          pendingLabel={t('deleteDialog.pending')}
          pending={deleting}
          onConfirm={(close) => {
            onDelete(deploy.slug, close)
          }}
          trigger={(open) => (
            <Button
              size="sm"
              variant="outline"
              aria-label={t('list.deleteLabel', { branch: deploy.branch })}
              onClick={open}
            >
              <TrashGlassIcon size="1.4em" aria-hidden="true" />
              {t('list.delete')}
            </Button>
          )}
        />
      </div>
    </li>
  )
}

export function BranchDeploysCard({
  appName,
  grouped = false,
}: {
  appName: string
  /** appName is an app of several services, not one service. */
  grouped?: boolean
}) {
  const { t } = useTranslation('branchDeploys')
  const canDeploy = useCanDeploy()
  const [creating, setCreating] = useState(false)
  const query = useBranchDeploys(appName)
  const save = useSetBranchDeploySettings(appName)
  const remove = useDeleteBranchDeploy(appName)

  const settings = query.data?.settings
  const [draft, setDraft] = useState<{
    mode: BranchDeployMode
    text: string
    database: BranchDatabaseStrategy
  } | null>(null)
  const mode = draft?.mode ?? settings?.mode ?? 'off'
  const patternText = draft?.text ?? settings?.patterns.join('\n') ?? ''
  const database = draft?.database ?? settings?.database_strategy ?? 'none'

  function onSave() {
    save.mutate(
      {
        mode,
        patterns: splitPatterns(patternText),
        database_strategy: database,
      },
      {
        onSuccess: () => {
          setDraft(null)
          toast.add({ title: t('settings.saved'), type: 'success' })
        },
        onError: (err) => {
          toast.add({
            title: t('settings.saveError'),
            description: err.message,
            type: 'error',
          })
        },
      },
    )
  }

  function onDelete(slug: string, close: () => void) {
    remove.mutate(slug, {
      onSuccess: () => {
        toast.add({ title: t('deleteDialog.success'), type: 'success' })
        close()
      },
      onError: (err) => {
        toast.add({
          title: t('deleteDialog.error'),
          description: err.message,
          type: 'error',
        })
      },
    })
  }

  const modeLabel: Record<BranchDeployMode, string> = {
    off: t('settings.modeOff'),
    all: t('settings.modeAll'),
    patterns: t('settings.modePatterns'),
  }
  const databaseLabel: Record<BranchDatabaseStrategy, string> = {
    none: t('settings.databaseNone'),
    fresh: t('settings.databaseFresh'),
    seed: t('settings.databaseSeed'),
  }
  const deploys = query.data?.deploys ?? []

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <CardTitle>{t('title')}</CardTitle>
          <Button
            size="sm"
            variant="outline"
            disabled={!canDeploy}
            aria-describedby={
              canDeploy ? undefined : 'new-preview-no-permission'
            }
            onClick={() => setCreating(true)}
          >
            <PlusGlassIcon size="1.4em" aria-hidden="true" />
            {t('create.button')}
          </Button>
        </div>
        <p className="text-sm text-muted-foreground">{t('description')}</p>
        {canDeploy ? null : (
          <p
            id="new-preview-no-permission"
            className="text-xs text-muted-foreground"
          >
            {t('create.noPermission')}
          </p>
        )}
        {creating ? (
          <Suspense fallback={null}>
            <NewPreviewDialog
              appName={appName}
              grouped={grouped}
              onClose={() => setCreating(false)}
            />
          </Suspense>
        ) : null}
      </CardHeader>
      <CardContent className="space-y-6">
        <div className="space-y-4">
          <Field>
            <FieldLabel htmlFor="branch-deploy-mode">
              {t('settings.mode')}
            </FieldLabel>
            <Select
              value={mode}
              onValueChange={(value) => {
                if (value)
                  setDraft({
                    mode: value,
                    text: patternText,
                    database,
                  })
              }}
            >
              <SelectTrigger
                id="branch-deploy-mode"
                className="w-full max-w-xs"
              >
                <SelectValue>{modeLabel[mode]}</SelectValue>
              </SelectTrigger>
              <SelectContent>
                {MODES.map((m) => (
                  <SelectItem key={m} value={m}>
                    {modeLabel[m]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          {mode === 'patterns' ? (
            <Field>
              <FieldLabel htmlFor="branch-deploy-patterns">
                {t('settings.patterns')}
              </FieldLabel>
              <Textarea
                id="branch-deploy-patterns"
                className="min-h-24 font-mono"
                value={patternText}
                placeholder={t('settings.patternsPlaceholder')}
                onChange={(e) => {
                  setDraft({ mode, text: e.target.value, database })
                }}
              />
              <FieldHint>{t('settings.patternsHint')}</FieldHint>
            </Field>
          ) : null}
          {mode !== 'off' ? (
            <Field>
              <FieldLabel htmlFor="branch-deploy-database">
                {t('settings.database')}
              </FieldLabel>
              <Select
                value={database}
                onValueChange={(value) => {
                  if (value)
                    setDraft({ mode, text: patternText, database: value })
                }}
              >
                <SelectTrigger
                  id="branch-deploy-database"
                  className="w-full max-w-xs"
                >
                  <SelectValue>{databaseLabel[database]}</SelectValue>
                </SelectTrigger>
                <SelectContent>
                  {DATABASE_STRATEGIES.map((s) => (
                    <SelectItem key={s} value={s}>
                      {databaseLabel[s]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <FieldHint>
                {database === 'seed'
                  ? t('settings.databaseSeedWarning')
                  : t('settings.databaseHint')}
              </FieldHint>
            </Field>
          ) : null}
          {settings ? (
            <p className="text-xs text-muted-foreground">
              {settings.production_branch
                ? `${t('settings.productionNote', { branch: settings.production_branch })} `
                : ''}
              {t('settings.idleNote', { hours: settings.idle_ttl_hours })}
            </p>
          ) : null}
          <Button onClick={onSave} disabled={save.isPending || !settings}>
            {save.isPending ? t('settings.saving') : t('settings.save')}
          </Button>
        </div>

        <div>
          <h3 className="text-sm font-medium">{t('list.title')}</h3>
          {query.isError ? (
            <div className="flex flex-wrap items-center gap-2 py-3">
              <p role="alert" className="text-sm text-destructive">
                {t('list.loadError')}
              </p>
              <Button
                size="sm"
                variant="outline"
                disabled={query.isFetching}
                onClick={() => {
                  void query.refetch()
                }}
              >
                {t('common:actions.retry')}
              </Button>
            </div>
          ) : deploys.length === 0 && !query.isPending ? (
            <EmptyState
              compact
              icon={<GitBranchGlassIcon className="size-6" />}
              title={t('list.emptyTitle')}
              description={
                settings?.mode === 'off'
                  ? t('list.emptyOff')
                  : t('list.emptyOn')
              }
            />
          ) : (
            <ul className="divide-y">
              {deploys.map((d) => (
                <BranchDeployRow
                  key={d.slug}
                  deploy={d}
                  onDelete={onDelete}
                  deleting={remove.isPending}
                />
              ))}
            </ul>
          )}
          {query.data ? (
            <div className="mt-3 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <span>{t('list.localHint')}</span>
              <code className="rounded bg-muted px-1.5 py-0.5 font-mono">
                {`${LOCAL_PREVIEW_COMMAND} --app ${appName}`}
              </code>
              <CopyButton
                value={`${LOCAL_PREVIEW_COMMAND} --app ${appName}`}
                aria-label={t('list.localCopy')}
              />
            </div>
          ) : null}
        </div>
      </CardContent>
    </Card>
  )
}
