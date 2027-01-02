import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useTextFilePick } from '../hooks/useTextFilePick'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Label } from '@/components/ui/label'
import { AppImportSSHConnect } from './AppImportSSHConnect'
import { RuntimeSettingsButton } from './settingsKit/RuntimeSettingsButton'
import { MigrationSourceTest } from './MigrationSourceTest'
import {
  useConnectAppImportSession,
  useCreateAppImportSession,
  type AppImportSource,
} from '../queries/appImport'
import type { WizardSource } from '../lib/migrateSources'

type Mode = 'api' | 'docker' | 'compose' | 'dokku' | 'ssh' | 'dokku-ssh'
const PRIVATE_KEYS = [
  'networking.import_allow_private',
  'networking.import_allow_loopback',
] as const
const API_PLATFORMS = ['coolify', 'dokploy', 'caprover'] as const
type ApiPlatform = (typeof API_PLATFORMS)[number]

function isApiPlatform(p: string | undefined): p is ApiPlatform {
  return API_PLATFORMS.some((x) => x === p)
}
type FileMode = Exclude<Mode, 'api' | 'ssh' | 'dokku-ssh'>

const FILE_MODES: readonly string[] = ['docker', 'compose', 'dokku']

function isFileMode(m: string | undefined): m is FileMode {
  return m !== undefined && FILE_MODES.includes(m)
}

function initialMode(p: string | undefined): Mode {
  if (p === 'docker-ssh' || p === 'ssh') return 'ssh'
  // Reading the host over SSH is the recommended way to move Dokku apps.
  if (p === 'dokku-ssh' || p === 'dokku') return 'dokku-ssh'
  return isFileMode(p) ? p : 'api'
}

function isSSHMode(m: Mode): m is 'ssh' | 'dokku-ssh' {
  return m === 'ssh' || m === 'dokku-ssh'
}

function initialPlatform(p: string | undefined): ApiPlatform {
  return isApiPlatform(p) ? p : 'coolify'
}

interface Props {
  // Set when re-attaching the token to an existing session.
  reconnect?: { id: string; url: string; platform: string }
  // Set when the source was already picked, which hides the pickers here.
  source?: WizardSource
  onCreated: (id: string) => void
}

export function AppImportConnect({ reconnect, source, onCreated }: Props) {
  const { t } = useTranslation('migration')
  const { t: ti } = useTranslation('inlineSettings')
  const create = useCreateAppImportSession()
  const connect = useConnectAppImportSession()
  const picker = useTextFilePick()
  const [url, setUrl] = useState(reconnect?.url ?? '')
  const [token, setToken] = useState('')
  const [mode, setMode] = useState<Mode>(
    initialMode(reconnect?.platform ?? source),
  )
  const [platform, setPlatform] = useState<ApiPlatform>(
    initialPlatform(reconnect?.platform ?? source),
  )
  const picked = !!reconnect || !!source
  const [appName, setAppName] = useState('')
  const [snapshot, setSnapshot] = useState('')
  const [project, setProject] = useState('')
  const [loopback, setLoopback] = useState(false)
  const [priv, setPriv] = useState(false)
  const [insecure, setInsecure] = useState(false)
  const pending = create.isPending || connect.isPending
  const error = create.error ?? connect.error

  function buildSource(): AppImportSource {
    const fileMode = isFileMode(mode) ? mode : null
    return {
      platform: fileMode ?? platform,
      url: fileMode ? `file://${fileMode}` : url.trim(),
      token: fileMode ? '' : token,
      snapshot: fileMode ? snapshot : undefined,
      dokku_app_name: mode === 'dokku' ? appName.trim() : undefined,
      project: mode === 'compose' ? project.trim() || undefined : undefined,
      databases: mode === 'compose' ? 'managed' : undefined,
      allow_loopback: loopback || undefined,
      allow_private: priv || undefined,
      insecure_tls: insecure || undefined,
    }
  }

  function onSubmit(e: FormEvent) {
    e.preventDefault()
    if (isSSHMode(mode)) return
    const source = buildSource()
    const done = (id: string) => {
      setToken('')
      setSnapshot('')
      onCreated(id)
    }
    if (reconnect) {
      connect.mutate(
        { id: reconnect.id, source },
        { onSuccess: (s) => done(s.id) },
      )
      return
    }
    create.mutate(source, { onSuccess: (s) => done(s.id) })
  }

  return (
    <form onSubmit={onSubmit} className="space-y-4">
      <div className="space-y-1">
        <h3 className="text-base font-semibold">
          {reconnect
            ? t('appImport.connect.reconnectTitle')
            : mode === 'api'
              ? t('appImport.connect.title', {
                  name: t(`appImport.connect.platformName.${platform}`),
                })
              : t(`appImport.connect.mode.${mode}`)}
        </h3>
        {isFileMode(mode) ? null : (
          <p className="text-sm text-muted-foreground">
            {t('appImport.connect.description')}
          </p>
        )}
      </div>
      {picked && source !== 'dokku' ? null : (
        <div className="flex flex-wrap gap-2" role="group">
          {(picked
            ? (['dokku-ssh', 'dokku'] as const)
            : ([
                'api',
                'docker',
                'compose',
                'dokku',
                'dokku-ssh',
                'ssh',
              ] as const)
          ).map((m) => (
            <Button
              key={m}
              type="button"
              size="sm"
              variant={mode === m ? 'default' : 'outline'}
              aria-pressed={mode === m}
              onClick={() => setMode(m)}
            >
              {t(`appImport.connect.mode.${m}`)}
            </Button>
          ))}
        </div>
      )}
      {isSSHMode(mode) ? (
        <AppImportSSHConnect
          key={mode}
          reconnect={reconnect}
          platform={mode === 'dokku-ssh' ? 'dokku-ssh' : 'docker-ssh'}
          onCreated={onCreated}
        />
      ) : isFileMode(mode) ? (
        <div className="space-y-2">
          <p className="text-sm text-muted-foreground">
            {t(`appImport.connect.fileDescription.${mode}`)}
          </p>
          <code className="block rounded-md bg-muted px-3 py-2 text-sm">
            {t(`appImport.connect.fileCommand.${mode}`)}
          </code>
          {mode === 'dokku' ? (
            <div className="space-y-1.5">
              <Label htmlFor="appimport-appname">
                {t('appImport.connect.appName')}
              </Label>
              <Input
                id="appimport-appname"
                required
                autoComplete="off"
                value={appName}
                onChange={(e) => setAppName(e.target.value)}
              />
            </div>
          ) : null}
          {mode === 'compose' ? (
            <div className="space-y-1.5">
              <Label htmlFor="appimport-project">
                {t('appImport.connect.project')}
              </Label>
              <Input
                id="appimport-project"
                autoComplete="off"
                value={project}
                onChange={(e) => setProject(e.target.value)}
              />
            </div>
          ) : null}
          <Label htmlFor="appimport-snapshot">
            {t(`appImport.connect.fileLabel.${mode}`)}
          </Label>
          <Textarea
            id="appimport-snapshot"
            required
            rows={8}
            autoComplete="off"
            spellCheck={false}
            className="font-mono text-xs"
            value={snapshot}
            onChange={(e) => setSnapshot(e.target.value)}
          />
          <Input
            type="file"
            aria-label={t('appImport.connect.snapshotFile')}
            onChange={(e) => {
              void picker.read(e.target.files?.[0]).then((text) => {
                if (text !== null) setSnapshot(text)
              })
            }}
          />
          {picker.error ? (
            <p role="alert" className="text-sm text-destructive">
              {picker.error}
            </p>
          ) : null}
          <p className="text-xs text-muted-foreground">
            {t('appImport.connect.snapshotHelp')}
          </p>
        </div>
      ) : (
        <div className="space-y-3">
          {picked ? null : (
            <div
              className="flex flex-wrap gap-2"
              role="group"
              aria-label={t('appImport.connect.platform')}
            >
              {API_PLATFORMS.map((p) => (
                <Button
                  key={p}
                  type="button"
                  size="sm"
                  variant={platform === p ? 'default' : 'outline'}
                  aria-pressed={platform === p}
                  onClick={() => setPlatform(p)}
                >
                  {t(`appImport.connect.platformName.${p}`)}
                </Button>
              ))}
            </div>
          )}
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="appimport-url">
                {t('appImport.connect.url', {
                  name: t(`appImport.connect.platformName.${platform}`),
                })}
              </Label>
              <Input
                id="appimport-url"
                required
                type="url"
                readOnly={!!reconnect}
                placeholder={`https://${platform}.example.com`}
                value={url}
                onChange={(e) => setUrl(e.target.value)}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="appimport-token">
                {t(`appImport.connect.tokenFor.${platform}`)}
              </Label>
              <Input
                id="appimport-token"
                required
                type="password"
                autoComplete="off"
                value={token}
                onChange={(e) => setToken(e.target.value)}
              />
              <p className="text-xs text-muted-foreground">
                {t('appImport.connect.tokenHelp')}
              </p>
            </div>
          </div>
        </div>
      )}
      {isSSHMode(mode) || isFileMode(mode) ? null : (
        <fieldset className="space-y-2">
          <legend className="mb-2 text-sm text-muted-foreground">
            {t('appImport.connect.network')}
          </legend>
          <Label className="flex items-center gap-2 font-normal">
            <Checkbox
              aria-label={t('appImport.connect.loopback')}
              checked={loopback}
              onCheckedChange={(v) => setLoopback(v === true)}
            />
            {t('appImport.connect.loopback')}
          </Label>
          <Label className="flex items-center gap-2 font-normal">
            <Checkbox
              aria-label={t('appImport.connect.private')}
              checked={priv}
              onCheckedChange={(v) => setPriv(v === true)}
            />
            {t('appImport.connect.private')}
          </Label>
          <Label className="flex items-center gap-2 font-normal">
            <Checkbox
              aria-label={t('appImport.connect.insecure')}
              checked={insecure}
              onCheckedChange={(v) => setInsecure(v === true)}
            />
            {t('appImport.connect.insecure')}
          </Label>
          <p className="text-xs text-muted-foreground">
            {t('appImport.connect.networkHelp')}
          </p>
          {priv || loopback ? (
            <RuntimeSettingsButton
              title={ti('titles.importPrivate')}
              settingKeys={PRIVATE_KEYS}
            />
          ) : null}
        </fieldset>
      )}
      {isSSHMode(mode) ? null : (
        <p className="text-xs text-muted-foreground">
          {t('appImport.connect.readOnly')}
        </p>
      )}
      {error && !isSSHMode(mode) ? (
        <Alert variant="destructive">
          <AlertTitle>{t('appImport.connect.error')}</AlertTitle>
          <AlertDescription className="break-words whitespace-pre-wrap">
            {error.message}
          </AlertDescription>
        </Alert>
      ) : null}
      {isSSHMode(mode) ? null : (
        <div className="space-y-3">
          {mode === 'api' ? (
            <MigrationSourceTest
              name={t(`appImport.connect.platformName.${platform}`)}
              build={buildSource}
              disabled={pending || url.trim() === '' || token === ''}
            />
          ) : null}
          <Button type="submit" disabled={pending}>
            {pending
              ? t('appImport.connect.submitting')
              : t('appImport.connect.submit')}
          </Button>
        </div>
      )}
    </form>
  )
}
