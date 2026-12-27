import { copyText } from '@/lib/clipboard'
import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import { ListGlassIcon, RefreshCwGlassIcon } from '@thesvg/ui-react'
import type { AppDetail } from '../../types/appDetail'
import { useRestartApp } from '../../queries/apps'
import { useNavigate } from '@tanstack/react-router'
import { useGitSource } from '../../queries/gitSources'
import { useRebuildApp } from '../../queries/rebuildApp'
import {
  EnvApiError,
  exportEnv,
  revealValue,
  useConvertToSecret,
  useEnvSettings,
  useUpdateEnvSettings,
  type ExportFormat,
} from '../../queries/envProtection'
import { useEnvNotes } from '../../queries/envNotes'
import { useEnvEditorState } from '../../hooks/useEnvEditorState'
import { useUnsavedGuard } from '../../hooks/useUnsavedGuard'
import { envFileTooLarge, useEnvFileDrop } from '../../hooks/useEnvFileDrop'
import { parseEnvBlock, parseEnvReport, repeatedKeys } from '../../lib/envParse'
import { EnvTextWarnings } from './EnvTextWarnings'
import { useRevealedValues } from '../../hooks/useRevealedValues'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import {
  applyDotenv,
  MASKED_VALUE,
  rowsToDotenv,
  type EnvRow,
} from '../../lib/envRows'
import { HelpLink } from '../HelpLink'
import { BoundEnvSection } from './BoundEnvSection'
import { AddVariableRow } from './AddVariableRow'
import { EnvEditorToolbar } from './EnvEditorToolbar'
import { RuntimeSettingsButton } from '../settingsKit/RuntimeSettingsButton'
import { EnvPolicyNotice } from './EnvPolicyNotice'
import { EnvRowList } from './EnvRowList'
import { ENV_ROW_GRID, EnvVarRow } from './EnvVarRow'
import { ReviewChangesDialog } from './ReviewChangesDialog'
import { EnvConflictDialog } from './EnvConflictDialog'
import { StepUpDialog } from './StepUpDialog'
import {
  Alert,
  AlertAction,
  AlertDescription,
  AlertTitle,
} from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { Textarea } from '@/components/ui/textarea'
import { toast, toastAction } from '@/components/ui/toast'

const RenameVariableDialog = lazy(() => import('./RenameVariableDialog'))
const EnvNoteDialog = lazy(() => import('./EnvNoteDialog'))

// A name filter only helps once the list no longer fits on a screen.
const REVEAL_KEYS = ['auth.secret_reveal'] as const

const FILTER_AFTER = 8

function download(name: string, text: string, json: boolean) {
  const blob = new Blob([text], {
    type: json ? 'application/json' : 'text/plain',
  })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  URL.revokeObjectURL(url)
}

export interface EnvFocusRequest {
  key: string
  action: 'focus' | 'convert'
  reason?: string
  nonce: number
}

export function EnvironmentEditor({
  app,
  request,
}: {
  app: AppDetail
  request?: EnvFocusRequest | null
}) {
  const { t } = useTranslation('envEditor')
  const { t: tc } = useTranslation('envContract')
  const { t: ta } = useTranslation('appSetup')
  const state = useEnvEditorState(app)
  const { t: ti } = useTranslation('inlineSettings')
  const settings = useEnvSettings(app.name)
  const notes = useEnvNotes(app.name).data
  const [noteKey, setNoteKey] = useState<string | null>(null)
  const revealed = useRevealedValues()
  const updateSettings = useUpdateEnvSettings(app.name)
  const convert = useConvertToSecret(app.name)
  const restartApp = useRestartApp()
  const rebuild = useRebuildApp(app.name)
  const gitSource = useGitSource(app.name)
  const navigate = useNavigate()
  const [rebuildKeys, setRebuildKeys] = useState<string[]>([])
  const [mode, setMode] = useState<'table' | 'bulk'>('table')
  const [filter, setFilter] = useState('')
  const [bulkText, setBulkText] = useState('')
  const [bulkStart, setBulkStart] = useState('')
  const guard = useUnsavedGuard(mode === 'bulk' && bulkText !== bulkStart)
  const retypeBlocked = state.retypeKeys.length > 0
  const [adding, setAdding] = useState<{ key?: string } | null>(null)
  const [reviewOpen, setReviewOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)
  const [convertKey, setConvertKey] = useState<string | null>(null)
  const [renameKey, setRenameKey] = useState<string | null>(null)
  const [focusNote, setFocusNote] = useState<{
    key: string
    reason: string
  } | null>(null)
  const [handledNonce, setHandledNonce] = useState(0)

  const showError = useCallback(
    (error: unknown) => {
      let title = error instanceof Error ? error.message : String(error)
      if (error instanceof EnvApiError && error.code === 'reveal_disabled')
        title = t('errors.revealDisabled')
      if (error instanceof EnvApiError && error.code === 'app_write_only')
        title = t('errors.writeOnly')
      toast.add({ title, type: 'error' })
    },
    [t],
  )
  const gate = useStepUpGate(showError)

  const policy = settings.data
  const writeOnly =
    policy?.secrets_write_only ?? app.secrets_write_only ?? false
  const canReveal =
    policy !== undefined &&
    policy.policy_valid &&
    policy.reveal_policy !== 'disabled' &&
    !writeOnly
  const secretsConfigured = policy?.secrets_configured ?? true
  const scope = (action: 'reveal' | 'export' | 'manage') => ({
    action,
    app: app.name,
  })

  const ownKeys = useMemo(
    () =>
      new Set(
        state.rows
          .filter((r) => r.origin === 'own' && !r.removed)
          .map((r) => r.key),
      ),
    [state.rows],
  )
  const ownRows = state.rows.filter((r) => r.origin === 'own')

  // A fix request from the contract card is applied once, during render.
  if (request && handledNonce !== request.nonce) {
    setHandledNonce(request.nonce)
    setFilter('')
    setFocusNote(
      request.reason ? { key: request.key, reason: request.reason } : null,
    )
    if (request.action === 'convert' && ownKeys.has(request.key)) {
      setConvertKey(request.key)
    } else {
      setMode('table')
      if (!ownKeys.has(request.key)) setAdding({ key: request.key })
    }
  }
  useEffect(() => {
    if (!request || request.action !== 'focus') return
    const row = document.querySelector<HTMLElement>(
      `[data-env-key="${CSS.escape(request.key)}"]`,
    )
    row?.scrollIntoView({ block: 'center' })
    row?.querySelector<HTMLElement>('input, textarea, button')?.focus()
  }, [request])
  const scanVars = useMemo(() => {
    const out: Record<string, string> = {}
    const touched = new Set(
      state.changes.filter((c) => c.kind !== 'removed').map((c) => c.key),
    )
    for (const r of state.rows) {
      if (
        r.origin === 'own' &&
        !r.removed &&
        r.type === 'plain' &&
        r.value !== MASKED_VALUE &&
        touched.has(r.key)
      )
        out[r.key] = r.value
    }
    return out
  }, [state.rows, state.changes])
  const storeAsSecrets = useCallback(
    (keys: string[]) => {
      const set = new Set(keys)
      state.replaceRows(
        state.rows.map((r) =>
          r.origin === 'own' && r.type === 'plain' && set.has(r.key)
            ? { ...r, type: 'secret' as const }
            : r,
        ),
      )
    },
    [state],
  )
  const inheritedRows = state.rows.filter(
    (r) => r.origin === 'inherited' && !ownKeys.has(r.key),
  )

  // Only hides rows: edits, review and save still cover every variable.
  const canFilter = ownRows.length + inheritedRows.length > FILTER_AFTER
  const needle = canFilter ? filter.trim().toLowerCase() : ''
  const matches = (row: EnvRow) => row.key.toLowerCase().includes(needle)
  const shownOwn = needle ? ownRows.filter(matches) : ownRows
  const shownInherited = needle ? inheritedRows.filter(matches) : inheritedRows

  const reveal = (row: EnvRow) => {
    void gate.guard(
      scope('reveal'),
      async () => {
        const res = await revealValue(app.name, row.key, row.type === 'secret')
        revealed.reveal(row.key, res.value, res.hide_after_seconds)
      },
      row.key,
    )
  }

  const runExport = (format: ExportFormat, full: boolean) => {
    const file = `${app.name}${format === 'json' ? '.env.json' : '.env'}`
    const run = async () => {
      download(file, await exportEnv(app.name, format, full), format === 'json')
    }
    if (!full) {
      run().catch(showError)
      return
    }
    void gate.guard(scope('export'), run)
  }

  const setSensitivity = (key: string, value: boolean | null) => {
    void gate.guard(scope('manage'), async () => {
      await updateSettings.mutateAsync({
        sensitive_overrides: { [key]: value },
      })
    })
  }

  const setWriteOnly = (value: boolean) => {
    void gate.guard(scope('manage'), async () => {
      await updateSettings.mutateAsync({ secrets_write_only: value })
      if (value) revealed.hideAll()
    })
  }

  const toggleMode = () => {
    if (mode === 'table') {
      const text = rowsToDotenv(state.rows, revealed.values)
      setBulkText(text)
      setBulkStart(text)
      setMode('bulk')
      return
    }
    state.replaceRows(applyDotenv(state.rows, bulkText, revealed.values))
    setMode('table')
  }

  const importFile = (text: string) => {
    const base =
      mode === 'bulk' ? bulkText : rowsToDotenv(state.rows, revealed.values)
    state.replaceRows(
      applyDotenv(state.rows, `${base}\n${text}`, revealed.values),
    )
    setMode('table')
  }

  const warnDropped = (text: string) => {
    const { entries, skipped } = parseEnvReport(text)
    const repeated = repeatedKeys(entries)
    if (skipped.length > 0)
      toast.add({
        title: ta('envRows.skipped', {
          count: skipped.length,
          lines: skipped.join(', '),
        }),
        type: 'error',
      })
    if (repeated.length > 0)
      toast.add({
        title: ta('envRows.repeated', {
          count: repeated.length,
          keys: repeated.join(', '),
        }),
        type: 'error',
      })
  }

  // Size is checked before reading; contents are never logged or echoed.
  const readEnvFile = (file: File, review: boolean) => {
    if (envFileTooLarge(file)) {
      toast.add({ title: t('drop.tooLarge'), type: 'error' })
      return
    }
    void file.text().then((text) => {
      if (parseEnvBlock(text).length === 0) {
        toast.add({ title: t('drop.noVariables'), type: 'error' })
        return
      }
      importFile(text)
      warnDropped(text)
      if (review) {
        setSaveError(null)
        setReviewOpen(true)
      }
    })
  }
  const drop = useEnvFileDrop((file) => {
    readEnvFile(file, true)
  })

  const save = async () => {
    setSaving(true)
    setSaveError(null)
    try {
      setRebuildKeys(await state.save())
      setReviewOpen(false)
      toast.add({ title: t('saved'), type: 'success' })
    } catch (error) {
      setSaveError(error instanceof Error ? error.message : String(error))
    } finally {
      setSaving(false)
    }
  }

  const copy = (value: string) => {
    void copyText(value, undefined, { title: t('actions.copied') })
  }

  const renderRow = (row: EnvRow) => (
    <EnvVarRow
      row={row}
      shadows={row.origin === 'own' ? state.inheritedTiers[row.key] : undefined}
      revealed={revealed.values[row.key]}
      expiresAt={revealed.expiresAt[row.key]}
      canReveal={canReveal}
      canConvert={secretsConfigured && row.sensitive}
      onChange={state.updateRow}
      onReveal={() => {
        reveal(row)
      }}
      onHide={() => {
        revealed.hide(row.key)
      }}
      onCopy={copy}
      onOverride={() => {
        setAdding({ key: row.key })
      }}
      onSensitivity={(value) => {
        setSensitivity(row.key, value)
      }}
      onConvert={() => {
        setConvertKey(row.key)
      }}
      onRename={
        state.dirty
          ? undefined
          : () => {
              setRenameKey(row.key)
            }
      }
      note={row.origin === 'own' ? notes?.[row.key] : undefined}
      onNote={
        notes && row.original
          ? () => {
              setNoteKey(row.key)
            }
          : undefined
      }
    />
  )

  return (
    <Card
      {...drop.handlers}
      className={drop.over ? 'ring-2 ring-ring' : undefined}
    >
      <CardHeader>
        <div className="flex items-start justify-between gap-2">
          <div className="space-y-1">
            <CardTitle>{t('title')}</CardTitle>
            <CardDescription>{t('description')}</CardDescription>
          </div>
          <HelpLink path="/environment-and-secrets" label={t('guide')} />
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        <EnvEditorToolbar
          mode={mode}
          dirty={state.dirty}
          canFullExport={canReveal}
          writeOnly={writeOnly}
          writeOnlyPending={updateSettings.isPending}
          onAdd={() => {
            setAdding({})
          }}
          onToggleMode={toggleMode}
          onImport={(file) => {
            readEnvFile(file, false)
          }}
          onExport={runExport}
          onWriteOnly={setWriteOnly}
          onReview={() => {
            setSaveError(null)
            setReviewOpen(true)
          }}
          reviewBlocked={retypeBlocked}
          onDiscard={state.discard}
          filter={canFilter && mode === 'table' ? filter : undefined}
          onFilter={setFilter}
        />
        <p
          role="status"
          className={`text-xs ${drop.over ? 'font-medium text-foreground' : 'text-muted-foreground'}`}
        >
          {drop.over ? t('drop.release') : t('drop.hint')}
        </p>
        <EnvPolicyNotice settings={policy} />
        <div className="flex justify-end">
          <RuntimeSettingsButton
            title={ti('titles.secretReveal')}
            settingKeys={REVEAL_KEYS}
            onClosed={() => void settings.refetch()}
          />
        </div>
        {retypeBlocked ? (
          <p role="status" className="text-sm text-warning">
            {t('value.retypeBlocked', { keys: state.retypeKeys.join(', ') })}
          </p>
        ) : null}
        {focusNote ? (
          <p role="status" className="text-sm text-warning">
            {tc('focusNote', {
              key: focusNote.key,
              reason: focusNote.reason,
            })}
          </p>
        ) : null}
        {rebuildKeys.length > 0 ? (
          <Alert>
            <RefreshCwGlassIcon size="1.4em" aria-hidden />
            <AlertTitle>{t('buildTime.noticeTitle')}</AlertTitle>
            <AlertDescription>
              {t('buildTime.noticeDescription', {
                keys: rebuildKeys.join(', '),
              })}
              {gitSource.isPending || gitSource.data
                ? ''
                : ` ${t('buildTime.noGitSource')}`}
            </AlertDescription>
            {gitSource.data ? (
              <AlertAction>
                <Button
                  type="button"
                  size="sm"
                  writeAction
                  disabled={rebuild.isPending}
                  onClick={() => {
                    rebuild.mutate(
                      { noCache: false },
                      {
                        onSuccess: (result) => {
                          setRebuildKeys([])
                          const deployId = result.id
                          toast.add({
                            title: t('buildTime.started', { name: app.name }),
                            type: 'success',
                            actionProps: deployId
                              ? toastAction(t('buildTime.view'), () => {
                                  void navigate({
                                    to: '/apps/$name/deploys/$deployId/logs',
                                    params: { name: app.name, deployId },
                                  })
                                })
                              : undefined,
                          })
                        },
                        onError: showError,
                      },
                    )
                  }}
                >
                  {t('buildTime.rebuild')}
                </Button>
              </AlertAction>
            ) : null}
          </Alert>
        ) : null}
        {app.env_dirty ? (
          <Alert>
            <RefreshCwGlassIcon size="1.4em" aria-hidden />
            <AlertTitle>{t('redeploy.title')}</AlertTitle>
            <AlertDescription>{t('redeploy.description')}</AlertDescription>
            <AlertAction>
              <Button
                type="button"
                size="sm"
                writeAction
                disabled={restartApp.isPending}
                onClick={() => {
                  restartApp.mutate(app.name, {
                    onSuccess: () =>
                      toast.add({
                        title: t('redeploy.restarting', { name: app.name }),
                        type: 'success',
                      }),
                    onError: showError,
                  })
                }}
              >
                {t('redeploy.restart')}
              </Button>
            </AlertAction>
          </Alert>
        ) : null}

        {mode === 'bulk' ? (
          <div className="space-y-2">
            <Textarea
              aria-label={t('bulk.label')}
              className="min-h-64 font-mono"
              spellCheck={false}
              value={bulkText}
              onChange={(e) => {
                setBulkText(e.target.value)
              }}
            />
            <p className="text-xs text-muted-foreground">{t('bulk.hint')}</p>
            <EnvTextWarnings text={bulkText} />
            <Button type="button" size="sm" onClick={toggleMode}>
              {t('bulk.apply')}
            </Button>
          </div>
        ) : (
          <div className="@container overflow-hidden rounded-lg border border-border">
            <div
              className={`${ENV_ROW_GRID} hidden border-b border-border bg-muted/40 text-xs font-medium text-muted-foreground @xl:grid`}
            >
              <span>{t('columns.key')}</span>
              <span>{t('columns.value')}</span>
              <span>{t('columns.type')}</span>
              <span>{t('columns.scope')}</span>
              <span className="sr-only">{t('columns.actions')}</span>
            </div>
            {adding ? (
              <AddVariableRow
                key={adding.key ?? 'new'}
                existingKeys={ownKeys}
                secretsConfigured={secretsConfigured}
                initialKey={adding.key}
                onAdd={(row) => {
                  state.addRow(row)
                  setAdding(null)
                }}
                onCancel={() => {
                  setAdding(null)
                }}
                onPasteBlock={(text) => {
                  importFile(text)
                  warnDropped(text)
                  setAdding(null)
                }}
              />
            ) : null}
            {ownRows.length === 0 && !adding ? (
              <EmptyState
                icon={<ListGlassIcon size="1.4em" />}
                title={t('empty.title')}
                description={t('empty.description')}
                action={
                  <Button
                    type="button"
                    size="sm"
                    onClick={() => {
                      setAdding({})
                    }}
                  >
                    {t('toolbar.add')}
                  </Button>
                }
              />
            ) : (
              <EnvRowList
                rows={shownOwn}
                label={t('title')}
                renderRow={renderRow}
              />
            )}
            {needle && shownOwn.length + shownInherited.length === 0 ? (
              <p role="status" className="p-3 text-sm text-muted-foreground">
                {t('filter.none', { query: filter.trim() })}
              </p>
            ) : null}
            {shownInherited.length > 0 ? (
              <section
                aria-label={t('inherited.title')}
                className="border-t border-border"
              >
                <div className="px-3 pt-3">
                  <h3 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight)">
                    {t('inherited.title')}
                  </h3>
                  <p className="text-xs text-muted-foreground">
                    {t('inherited.description')}
                  </p>
                </div>
                <EnvRowList
                  rows={shownInherited}
                  label={t('inherited.title')}
                  renderRow={renderRow}
                />
              </section>
            ) : null}
          </div>
        )}
        <BoundEnvSection app={app.name} />
      </CardContent>

      {state.remoteChanged ? (
        <p role="status" className="px-6 text-sm text-warning">
          {t('conflict.remote')}
        </p>
      ) : null}
      {state.lockedPending.length > 0 ? (
        <fieldset className="px-6 text-sm">
          <legend className="text-muted-foreground">
            {t('conflict.lockedTitle')}
          </legend>
          {state.lockedPending.map((key) => (
            <label key={key} className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={state.replaceLocked.has(key)}
                onChange={(e) => {
                  state.toggleReplaceLocked(key, e.target.checked)
                }}
              />
              {t('conflict.lockedReplace', { key })}
            </label>
          ))}
        </fieldset>
      ) : null}
      {state.conflict ? (
        <EnvConflictDialog
          open
          keys={state.conflict.keys}
          secretKeys={state.rows
            .filter((r) => r.type === 'secret')
            .map((r) => r.key)}
          saving={saving}
          onKeepMine={(keep) => {
            setSaving(true)
            void state
              .resolveConflict(keep)
              .then((keys) => {
                setRebuildKeys(keys)
                setReviewOpen(false)
              })
              .catch((e: unknown) => {
                setSaveError(e instanceof Error ? e.message : String(e))
              })
              .finally(() => {
                setSaving(false)
              })
          }}
          onReloadTheirs={state.discard}
          onClose={state.dismissConflict}
        />
      ) : null}
      <ReviewChangesDialog
        open={reviewOpen}
        confirmDisabled={state.lockedBlocked || retypeBlocked}
        changes={state.changes}
        saving={saving}
        error={saveError}
        scanApp={app.name}
        scanVars={scanVars}
        onStoreAsSecrets={storeAsSecrets}
        onConfirm={() => {
          void save()
        }}
        onOpenChange={setReviewOpen}
      />
      {guard}
      {noteKey !== null ? (
        <Suspense fallback={null}>
          <EnvNoteDialog
            app={app.name}
            envKey={noteKey}
            note={notes?.[noteKey] ?? ''}
            onClose={() => {
              setNoteKey(null)
            }}
          />
        </Suspense>
      ) : null}
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        subject={gate.pending?.subject}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
      {renameKey !== null ? (
        <Suspense fallback={null}>
          <RenameVariableDialog
            app={app.name}
            name={renameKey}
            onClose={() => {
              setRenameKey(null)
            }}
          />
        </Suspense>
      ) : null}
      <ConfirmDialog
        open={convertKey !== null}
        onOpenChange={(open) => {
          if (!open) setConvertKey(null)
        }}
        title={t('convert.title', { key: convertKey ?? '' })}
        description={t('convert.description')}
        consequences={[t('convert.consequence')]}
        confirmLabel={t('convert.confirm')}
        pendingLabel={t('convert.pending')}
        pending={convert.isPending}
        error={convert.error ? convert.error.message : null}
        onConfirm={() => {
          if (!convertKey) return
          const key = convertKey
          convert.mutate(key, {
            onSuccess: () => {
              setConvertKey(null)
              toast.add({ title: t('convert.done', { key }), type: 'success' })
            },
          })
        }}
      />
    </Card>
  )
}

// rev: 179085dc879a
