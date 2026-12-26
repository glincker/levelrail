import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  DownloadGlassIcon,
  EyeGlassIcon,
  EyeOffGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { EngineMark } from '@/components/EngineMark'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { toast } from '@/components/ui/toast'
import {
  buildConnectSnippets,
  CONNECT_DOWNLOAD_FILES,
  connectEndpoint,
  pullCommand,
  tunnelCommand,
  type ConnectMode,
  connectDatabase,
  connectFamily,
  connectHasPassword,
  connectUser,
  envVarName,
  LOOPBACK_HOST,
  connectFrameworks,
  downloadContent,
  type ConnectDownload,
  type ConnectFramework,
  type ConnectInput,
} from '@/lib/connectSnippets'
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { useDatabaseNetwork } from '../../queries/databaseAccess'
import {
  credentialsStepUpScope,
  revealDatabasePassword,
} from '../../queries/databaseCredentials'
import type { DatabaseResource } from '../../types/databaseDetail'
import { StepUpDialog } from '../env/StepUpDialog'
import { ConnectChip } from './ConnectChip'
import { ConnectCodeBlock } from './ConnectCodeBlock'
import { CONNECT_MODE_ICONS, ConnectIcon } from './connectIcons'
import { StackPicker } from './StackPicker'
import { ClipReveal } from '@/components/ui/ClipReveal'

const HIDE_AFTER_MS = 30_000
const DOWNLOADS: ConnectDownload[] = ['env', 'properties', 'yaml']

const MODES: ConnectMode[] = ['host', 'internal', 'remote']
const MAX_PORT = 65535
// Engines `databases pull` can load into a local container.
const PULL_ENGINES = new Set(['postgres', 'mysql', 'mariadb'])

function saveFile(filename: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

const FILENAMES: Partial<Record<ConnectFramework, string>> = {
  springYaml: 'application.yml',
  springProperties: 'application.properties',
  django: 'settings.py',
  rails: 'config/database.yml',
  prisma: 'schema.prisma',
  drizzle: 'db.ts',
  sqlalchemy: 'db.py',
  node: 'db.js',
  python: 'db.py',
  go: 'main.go',
  dotnet: 'appsettings.json',
  compose: 'compose.yaml',
  env: '.env',
}

export function ConnectDialog({
  database,
  open,
  onOpenChange,
}: {
  database: DatabaseResource
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('databases')
  const { t: tt } = useTranslation('traffic')
  const { copied, copy } = useCopyToClipboard()
  const { data: network } = useDatabaseNetwork(database.name)
  const [mode, setMode] = useState<ConnectMode>('host')
  const [stack, setStack] = useState<ConnectFramework | null>(null)
  const [tunnelPort, setTunnelPort] = useState<number | null>(null)
  const [password, setPassword] = useState<string | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const timer = useRef<number | null>(null)

  const hide = useCallback(() => {
    if (timer.current !== null) window.clearTimeout(timer.current)
    timer.current = null
    setPassword(null)
  }, [])
  useEffect(() => hide, [hide])

  const onGateError = useCallback(
    (e: unknown) => {
      const message = e instanceof Error ? e.message : t('connect.revealFailed')
      setFailure(message)
      toast.add({ title: message, type: 'error' })
    },
    [t],
  )
  const gate = useStepUpGate(onGateError)

  const reveal = async () => {
    setFailure(null)
    await gate.guard(credentialsStepUpScope(database.name), async () => {
      setPassword(await revealDatabasePassword(database.name))
      timer.current = window.setTimeout(hide, HIDE_AFTER_MS)
    })
  }

  const engine = database.engine
  const passwordRequired = network?.password_required ?? false
  const redisFamily = connectFamily(engine) === 'redis'
  // Redis-family passwords cannot be revealed here, only injected into linked apps.
  const hasPassword =
    connectHasPassword(engine) || (passwordRequired && !redisFamily)
  const published = network?.published
  const publishedPort = published?.host_port ?? database.public_port
  const isPublished =
    Boolean(published) || Boolean(database.publicly_accessible)
  const tls = network?.tls.enabled ?? database.tls_enabled ?? false
  const loopbackOnly =
    database.public_bind_address === 'private' ||
    (published?.bind.length
      ? published.bind.every((b) => b === LOOPBACK_HOST)
      : false)
  const internal = network
    ? { host: network.internal.host, port: network.internal.port }
    : null
  const localPort = tunnelPort ?? internal?.port ?? null
  const remote =
    isPublished && publishedPort && !loopbackOnly
      ? { host: window.location.hostname, port: publishedPort }
      : null

  const endpoint =
    internal && localPort
      ? connectEndpoint({ mode, internal, tunnelPort: localPort, remote })
      : null

  const input: ConnectInput | null = endpoint
    ? {
        engine,
        host: endpoint.host,
        port: endpoint.port,
        database: connectDatabase(engine, database.name),
        user: connectUser(engine, database.name),
        password,
        tls,
        passwordRequired,
      }
    : null
  const snippets = input ? buildConnectSnippets(input) : null
  const frameworks: ConnectFramework[] = connectFrameworks(engine)
  const activeStack =
    stack && frameworks.includes(stack) ? stack : (frameworks[0] ?? 'url')
  // Files carry the secret, so they unlock only after a reveal.
  const canDownload = !hasPassword || password !== null

  const download = (kind: ConnectDownload) => {
    if (!input) return
    const text = downloadContent(kind, input)
    if (text) saveFile(CONNECT_DOWNLOAD_FILES[kind], text)
  }

  const handleOpenChange = (next: boolean) => {
    if (!next) hide()
    onOpenChange(next)
  }

  return (
    <ModalShell open={open} onOpenChange={handleOpenChange} size="lg" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="flex items-center gap-2">
            <EngineMark engine={engine} className="size-5 shrink-0" />
            {t('connect.title', { name: database.name })}
          </DialogTitle>
          <DialogDescription>{t('connect.description')}</DialogDescription>
        </ModalHeader>

        <SegmentedControl
          aria-label={t('connect.where')}
          value={mode}
          onValueChange={setMode}
          className="h-auto min-h-9 w-full"
          options={MODES.map((id) => {
            const Mark = CONNECT_MODE_ICONS[id]
            return {
              value: id,
              label: t(`connect.mode.${id}`),
              icon: <Mark className="hidden size-4 sm:block" />,
            }
          })}
        />
        {mode === 'host' ? (
          <div className="space-y-1.5">
            {localPort ? (
              <ConnectCodeBlock
                filename={t('connect.tunnelCommand')}
                label={t('connect.tunnelCommand')}
                icon={<ConnectIcon id="cli" />}
                code={tunnelCommand(database.name, localPort)}
              />
            ) : null}
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <div className="flex items-center gap-2">
                <label htmlFor="connect-tunnel-port" className="text-xs">
                  {t('connect.localPort')}
                </label>
                <Input
                  id="connect-tunnel-port"
                  type="number"
                  min={1}
                  max={MAX_PORT}
                  className="h-8 w-24"
                  value={localPort ?? ''}
                  onChange={(e) => {
                    const n = Number(e.target.value)
                    setTunnelPort(
                      Number.isInteger(n) && n > 0 && n <= MAX_PORT ? n : null,
                    )
                  }}
                />
              </div>
              <p className="min-w-0 flex-1 basis-60 text-xs text-muted-foreground">
                {t('connect.tunnelNote')}
              </p>
            </div>
          </div>
        ) : null}
        {mode === 'host' && PULL_ENGINES.has(engine) ? (
          <div className="space-y-1.5">
            <ConnectCodeBlock
              filename={t('connect.pullCommand')}
              label={t('connect.pullCommand')}
              icon={<ConnectIcon id="cli" />}
              code={pullCommand(database.name)}
            />
            <p className="text-xs text-muted-foreground">
              {t('connect.pullNote')}
            </p>
          </div>
        ) : null}
        {mode === 'internal' ? (
          <p className="text-xs text-muted-foreground">
            {t('connect.internalNote', { var: envVarName(engine) })}
          </p>
        ) : null}
        {mode === 'remote' && !remote ? (
          <div className="flex flex-wrap items-center gap-2">
            <p className="text-xs text-muted-foreground">
              {t('connect.remoteUnavailable')}
            </p>
            <Button
              size="sm"
              variant="outline"
              nativeButton={false}
              render={
                <Link
                  to="/databases/$name/networking"
                  params={{ name: database.name }}
                />
              }
            >
              {t('connect.openNetworking')}
            </Button>
          </div>
        ) : null}

        {input && snippets ? (
          <>
            <div className="flex flex-wrap items-center gap-1.5">
              {(
                [
                  ['host', input.host],
                  ['port', String(input.port)],
                  ['database', input.database],
                  ['user', input.user],
                ] as const
              )
                .filter(([, value]) => value)
                .map(([key, value]) => (
                  <ConnectChip
                    key={key}
                    label={t(`connect.${key}`)}
                    value={value}
                  />
                ))}
              {hasPassword ? (
                <div className="flex max-w-full min-w-0 items-center gap-1.5 rounded-md border border-border py-0.5 pr-0.5 pl-2">
                  <span className="text-xs text-muted-foreground">
                    {t('connect.password')}
                  </span>
                  <span className="min-w-0 truncate font-mono text-[13px]">
                    <ClipReveal text={password ?? undefined} />
                    {password ?? '••••••••'}
                  </span>
                  {password ? (
                    <Button
                      size="icon-xs"
                      variant="ghost"
                      aria-label={tt('copy.copyLabel', {
                        label: t('connect.password'),
                      })}
                      onClick={() => {
                        copy(password)
                      }}
                    >
                      {copied ? (
                        <CheckGlassIcon size="1.4em" aria-hidden="true" />
                      ) : (
                        <CopyGlassIcon size="1.4em" aria-hidden="true" />
                      )}
                      <span className="sr-only" role="status">
                        {copied ? tt('copy.copied') : ''}
                      </span>
                    </Button>
                  ) : null}
                  <Button
                    size="icon-xs"
                    variant="ghost"
                    aria-label={
                      password ? t('connect.hidePassword') : t('connect.reveal')
                    }
                    aria-pressed={password !== null}
                    onClick={() => {
                      if (password) hide()
                      else void reveal()
                    }}
                  >
                    {password ? (
                      <EyeOffGlassIcon size="1.4em" aria-hidden="true" />
                    ) : (
                      <EyeGlassIcon size="1.4em" aria-hidden="true" />
                    )}
                  </Button>
                </div>
              ) : null}
            </div>
            <p className="text-xs text-muted-foreground">
              {hasPassword
                ? password
                  ? t('connect.autoHide')
                  : t('connect.placeholderNote')
                : passwordRequired
                  ? t('connect.passwordLinkedOnly')
                  : t('connect.noPassword')}
              {redisFamily && tls ? ` ${t('connect.selfSignedTls')}` : ''}
            </p>
            {failure ? (
              <Alert variant="destructive">
                <AlertDescription>{failure}</AlertDescription>
              </Alert>
            ) : null}

            <StackPicker
              available={frameworks}
              value={activeStack}
              onChange={setStack}
            />
            <ConnectCodeBlock
              filename={
                FILENAMES[activeStack] ?? t(`connect.tab.${activeStack}`)
              }
              label={t(`connect.tab.${activeStack}`)}
              icon={<ConnectIcon id={activeStack} />}
              code={snippets[activeStack] ?? ''}
              footer={
                <>
                  <span className="text-xs text-muted-foreground">
                    {t('connect.download')}
                  </span>
                  {DOWNLOADS.filter((k) => downloadContent(k, input)).map(
                    (k) => (
                      <Button
                        key={k}
                        size="xs"
                        variant="outline"
                        disabled={!canDownload}
                        onClick={() => {
                          download(k)
                        }}
                      >
                        <DownloadGlassIcon size="1.4em" aria-hidden="true" />
                        {CONNECT_DOWNLOAD_FILES[k]}
                      </Button>
                    ),
                  )}
                  {canDownload ? null : (
                    <span className="text-xs text-muted-foreground">
                      {t('connect.downloadLocked')}
                    </span>
                  )}
                </>
              }
            />
          </>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('connect.unavailable')}
          </p>
        )}

        <StepUpDialog
          scope={gate.pending?.scope ?? null}
          onVerified={() => {
            void gate.onVerified()
          }}
          onCancel={gate.cancel}
        />
      </div>
    </ModalShell>
  )
}
