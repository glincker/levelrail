import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { SettingsSection } from './settingsKit/SettingsSection'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { TerminalCopyButton } from '@/components/ui/terminal-block'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { formatDateTime } from '@/lib/formatDate'
import {
  useCreatePeerBackupCode,
  usePairPeerBackupTarget,
  usePeerBackupClients,
  useRevokePeerBackupClient,
} from '../queries/peerBackups'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useServerBase } from '../lib/serverAddress'
import { LoadError } from './LoadError'

// Both halves of server to server backups: add another server as a copy
// target, or hand out a code so another server can store its copies here.
export function PeerBackupCard() {
  const { t } = useTranslation('settings')
  const { t: ts } = useTranslation('settingsSections')
  const { can } = useAbilities()
  const isRoot = can('root')
  const pair = usePairPeerBackupTarget()
  const createCode = useCreatePeerBackupCode()
  const clients = usePeerBackupClients(isRoot)
  const revoke = useRevokePeerBackupClient()
  const [name, setName] = useState('')
  const [code, setCode] = useState('')
  const { base } = useServerBase()
  const [url, setUrl] = useState(base)

  const submit = (event: FormEvent) => {
    event.preventDefault()
    pair.mutate(
      { name: name.trim(), code: code.trim() },
      {
        onSuccess: () => {
          setName('')
          setCode('')
          toast.add({
            title: t('backupTargetsPage.peer.added'),
            type: 'success',
          })
        },
      },
    )
  }

  return (
    <SettingsSection
      id="peer-backup"
      icon={<ServerGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('backupTargetsPage.peer.title')}
      description={t('backupTargetsPage.peer.description')}
      summary={ts('backupTargetsPage.sections.peer.summary')}
      keywords={ts('backupTargetsPage.sections.peer.keywords')}
    >
      <div className="grid gap-6 p-4 md:grid-cols-2">
        <form className="space-y-3" onSubmit={submit}>
          <h3 className="font-medium">
            {t('backupTargetsPage.peer.sendTitle')}
          </h3>
          <Field>
            <FieldLabel>{t('backupTargetsPage.peer.name')}</FieldLabel>
            <Input
              value={name}
              onChange={(e) => {
                setName(e.target.value)
              }}
            />
          </Field>
          <Field>
            <FieldLabel>{t('backupTargetsPage.peer.code')}</FieldLabel>
            <Input
              value={code}
              autoComplete="off"
              onChange={(e) => {
                setCode(e.target.value)
              }}
            />
          </Field>
          {pair.error ? (
            <Alert variant="destructive">
              <AlertDescription>{pair.error.message}</AlertDescription>
            </Alert>
          ) : null}
          <Button
            type="submit"
            disabled={!name.trim() || !code.trim() || pair.isPending}
          >
            {t('backupTargetsPage.peer.add')}
          </Button>
        </form>
        {isRoot ? (
          <div className="space-y-3">
            <h3 className="font-medium">
              {t('backupTargetsPage.peer.receiveTitle')}
            </h3>
            <Field>
              <FieldLabel>{t('backupTargetsPage.peer.url')}</FieldLabel>
              <Input
                value={url}
                onChange={(e) => {
                  setUrl(e.target.value)
                }}
              />
            </Field>
            <Button
              variant="outline"
              disabled={createCode.isPending}
              onClick={() => {
                createCode.mutate(url.trim())
              }}
            >
              {t('backupTargetsPage.peer.createCode')}
            </Button>
            {createCode.error ? (
              <Alert variant="destructive">
                <AlertDescription>{createCode.error.message}</AlertDescription>
              </Alert>
            ) : null}
            {createCode.data ? (
              <div className="space-y-1">
                <div className="flex items-center gap-2">
                  <TruncatedText
                    as="code"
                    text={createCode.data.code}
                    className="min-w-0 flex-1 truncate"
                  />
                  <TerminalCopyButton text={createCode.data.code} />
                </div>
                <p className="text-muted-foreground">
                  {t('backupTargetsPage.peer.expires', {
                    time: formatDateTime(createCode.data.expires_at),
                  })}
                </p>
              </div>
            ) : null}
            {!clients.data && clients.error ? (
              <LoadError
                error={clients.error}
                onRetry={() => void clients.refetch()}
              />
            ) : null}
            <ul className="space-y-2">
              {(clients.data ?? []).map((client) => (
                <li
                  key={client.id}
                  className="flex items-center justify-between gap-2"
                >
                  <TruncatedText
                    as="span"
                    text={client.name}
                    className="min-w-0 truncate"
                  />
                  <ConfirmAction
                    trigger={(open) => (
                      <Button variant="ghost" size="sm" onClick={open}>
                        {t('backupTargetsPage.peer.revoke')}
                      </Button>
                    )}
                    title={t('backupTargetsPage.peer.revokeTitle', {
                      name: client.name,
                    })}
                    consequences={[
                      t('backupTargetsPage.peer.revokeConsequence'),
                    ]}
                    confirmLabel={t('backupTargetsPage.peer.revoke')}
                    pending={revoke.isPending}
                    error={revoke.error?.message}
                    onConfirm={(close) => {
                      revoke.mutate(
                        { id: client.id, deleteFiles: false },
                        { onSuccess: close },
                      )
                    }}
                  />
                  <ConfirmAction
                    trigger={(open) => (
                      <Button variant="ghost" size="sm" onClick={open}>
                        {t('backupTargetsPage.peer.revokeDelete')}
                      </Button>
                    )}
                    title={t('backupTargetsPage.peer.revokeTitle', {
                      name: client.name,
                    })}
                    consequences={[
                      t('backupTargetsPage.peer.revokeDeleteConsequence'),
                    ]}
                    confirmLabel={t('backupTargetsPage.peer.revokeDelete')}
                    typedConfirm={client.name}
                    pending={revoke.isPending}
                    error={revoke.error?.message}
                    onConfirm={(close) => {
                      revoke.mutate(
                        { id: client.id, deleteFiles: true },
                        { onSuccess: close },
                      )
                    }}
                  />
                </li>
              ))}
            </ul>
          </div>
        ) : null}
      </div>
    </SettingsSection>
  )
}

// ref: 6357c64a9b31
