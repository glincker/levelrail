import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Progress } from '@/components/ui/progress'
import { useDropPublish } from '../../hooks/useDropPublish'
import { dropErrorKey } from '../../lib/dropError'
import { isAppName } from '../../lib/appName'
import { AppNameHint } from '../AppNameHint'
import { isZipFile, siteNameFrom } from '../../lib/zipSite'
import type {
  PublishDroppedSiteResult,
  UploadBuildType,
} from '../../queries/dropDeploy'
import { BuildLogLink } from './BuildLogLink'

const DEFAULT_PORT = '3000'
const MAX_PORT = 65535

interface Props {
  /** Existing app to rebuild from a new zip. Omit to create an app. */
  appName?: string
  onPublished?: (appName: string, result: PublishDroppedSiteResult) => void
}

/** Zip of source code, built on the server. Zip only: a folder pick would upload local secret files. */
export function ZipAppPublisher({ appName, onPublished }: Props) {
  const { t } = useTranslation('newApp')
  const id = useId()
  const { phase, run, reset } = useDropPublish(onPublished)
  const [file, setFile] = useState<File | null>(null)
  const [notZip, setNotZip] = useState(false)
  const [typedName, setTypedName] = useState<string | null>(null)
  const [port, setPort] = useState(DEFAULT_PORT)
  const [buildType, setBuildType] = useState<UploadBuildType>('railpack')
  const isNew = appName === undefined
  const name = isNew ? (typedName ?? siteNameFrom(file?.name ?? '')) : appName
  const busy = phase.state === 'busy'
  const portNumber = Number(port)
  const portInvalid =
    isNew &&
    (!Number.isInteger(portNumber) || portNumber < 1 || portNumber > MAX_PORT)
  const nameInvalid = isNew && !isAppName(name)
  const blocked = !file || busy || nameInvalid || portInvalid
  const failure = phase.state === 'error' ? dropErrorKey(phase.error) : null
  const stageLabel =
    phase.state === 'busy' ? t(`drop.stage.${phase.stage}`) : ''

  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        if (!file || blocked) return
        void run(
          { kind: 'zip', file, label: file.name, bytes: file.size },
          name,
          isNew,
          { buildType, port: isNew ? portNumber : undefined },
        )
      }}
    >
      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-48 flex-1 space-y-1">
          <Label htmlFor={`${id}-file`}>{t('zipApp.file')}</Label>
          <Input
            id={`${id}-file`}
            type="file"
            accept=".zip,application/zip"
            disabled={busy}
            onChange={(e) => {
              const picked = e.target.files?.[0] ?? null
              const ok = picked === null || isZipFile(picked)
              setNotZip(!ok)
              setFile(ok ? picked : null)
              reset()
            }}
          />
        </div>
        {isNew ? (
          <>
            <div className="space-y-1">
              <Label htmlFor={`${id}-name`}>{t('zipApp.name')}</Label>
              <Input
                id={`${id}-name`}
                value={name}
                disabled={busy}
                aria-invalid={file !== null && nameInvalid}
                onChange={(e) => setTypedName(e.target.value.toLowerCase())}
              />
              {file ? <AppNameHint value={name} onUse={setTypedName} /> : null}
            </div>
            <div className="w-24 space-y-1">
              <Label htmlFor={`${id}-port`}>{t('zipApp.port')}</Label>
              <Input
                id={`${id}-port`}
                inputMode="numeric"
                value={port}
                disabled={busy}
                aria-invalid={portInvalid}
                onChange={(e) => setPort(e.target.value)}
              />
            </div>
          </>
        ) : null}
        <div className="flex flex-col gap-1">
          <Label htmlFor={`${id}-build`}>{t('zipApp.build')}</Label>
          <NativeSelect
            id={`${id}-build`}
            value={buildType}
            disabled={busy}
            onChange={(e) => setBuildType(e.target.value as UploadBuildType)}
          >
            <option value="railpack">{t('zipApp.auto')}</option>
            <option value="dockerfile">{t('zipApp.dockerfile')}</option>
          </NativeSelect>
        </div>
        <Button type="submit" size="sm" disabled={blocked}>
          {failure
            ? t('drop.retry')
            : isNew
              ? t('zipApp.create')
              : t('zipApp.rebuild')}
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">{t('zipApp.hint')}</p>
      {notZip ? (
        <p role="alert" className="text-sm text-tone-danger">
          {t('zipApp.notZip')}
        </p>
      ) : null}
      {busy ? (
        <Progress
          value={
            phase.stage === 'uploading'
              ? Math.round(phase.progress * 100)
              : null
          }
          aria-label={stageLabel}
        >
          <span className="text-xs text-muted-foreground">{stageLabel}</span>
        </Progress>
      ) : null}
      {failure ? (
        <Alert variant="destructive" role="alert">
          <AlertDescription>
            {failure.key === 'drop.errors.tooLarge'
              ? t('zipApp.tooLarge')
              : t(failure.key)}
            {failure.detail ? ` ${failure.detail}` : ''}
          </AlertDescription>
        </Alert>
      ) : null}
      {phase.state === 'done' ? (
        <Alert role="status">
          <AlertDescription>
            {t('zipApp.done')}
            {onPublished ? null : (
              <BuildLogLink appName={name} deployId={phase.result.deployId} />
            )}
          </AlertDescription>
        </Alert>
      ) : null}
    </form>
  )
}

// ref: f77f93b3ca58
