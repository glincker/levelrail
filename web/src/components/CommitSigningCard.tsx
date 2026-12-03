import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { useCanWriteSensitive } from '../hooks/useCanWriteSensitive'
import {
  useCommitSigning,
  useSetCommitSigning,
  type CommitSigning,
} from '../queries/commitSigning'
import { useGitSource } from '../queries/gitSources'

// Key format sample, not prose, so it is not translated.
const KEY_EXAMPLE = 'ssh-ed25519 AAAA...'

function toKeys(text: string): string[] {
  return text
    .split('\n')
    .map((l) => l.trim())
    .filter((l) => l !== '')
}

// Signed commit policy for a connected git source; hidden until one exists.
export function CommitSigningCard({ appName }: { appName: string }) {
  const source = useGitSource(appName)
  if (!source.data) return null
  return <CommitSigningPanel appName={appName} />
}

function CommitSigningPanel({ appName }: { appName: string }) {
  const { t } = useTranslation('gitSource')
  const query = useCommitSigning(appName)
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('signing.title')}</CardTitle>
        <CardDescription>{t('signing.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        {query.error ? (
          <p role="alert" className="text-sm text-destructive">
            {query.error.message}
          </p>
        ) : null}
        {query.data ? (
          <CommitSigningForm
            key={JSON.stringify(query.data)}
            appName={appName}
            current={query.data}
          />
        ) : null}
      </CardContent>
    </Card>
  )
}

function CommitSigningForm({
  appName,
  current,
}: {
  appName: string
  current: CommitSigning
}) {
  const { t } = useTranslation('gitSource')
  const save = useSetCommitSigning(appName)
  const canWrite = useCanWriteSensitive()
  const [required, setRequired] = useState(current.required)
  const [text, setText] = useState(current.allowed_keys.join('\n'))
  const keys = toKeys(text)
  const missingKey = required && keys.length === 0
  const dirty =
    required !== current.required ||
    keys.join('\n') !== current.allowed_keys.join('\n')
  const requiredId = `${appName}-signing-required`
  const keysId = `${appName}-signing-keys`

  return (
    <form
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(
          { required, allowed_keys: keys },
          {
            onSuccess: () =>
              toast.add({ title: t('signing.saved'), type: 'success' }),
          },
        )
      }}
    >
      <div className="grid gap-3 sm:grid-cols-[14rem_minmax(0,1fr)]">
        <div className="flex items-center gap-2 self-start">
          <Switch
            id={requiredId}
            checked={required}
            disabled={!canWrite}
            onCheckedChange={setRequired}
          />
          <Label htmlFor={requiredId}>{t('signing.require')}</Label>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor={keysId}>{t('signing.keys')}</Label>
          <Textarea
            id={keysId}
            rows={3}
            className="font-mono text-xs"
            spellCheck={false}
            readOnly={!canWrite}
            placeholder={KEY_EXAMPLE}
            aria-describedby={`${keysId}-hint`}
            value={text}
            onChange={(e) => {
              setText(e.target.value)
            }}
          />
          <p id={`${keysId}-hint`} className="text-xs text-muted-foreground">
            {t('signing.keysHint')}
          </p>
        </div>
      </div>
      {missingKey ? (
        <p role="alert" className="text-sm text-destructive">
          {t('signing.needKey')}
        </p>
      ) : null}
      {save.error ? (
        <p role="alert" className="text-sm text-destructive">
          {save.error.message}
        </p>
      ) : null}
      <Button
        type="submit"
        size="sm"
        writeAction
        disabled={!canWrite || !dirty || missingKey || save.isPending}
      >
        {save.isPending ? t('signing.saving') : t('signing.save')}
      </Button>
    </form>
  )
}

// ref: f80e37a074c7
