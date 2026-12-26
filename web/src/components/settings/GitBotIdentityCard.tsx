import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BotGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { useActionFeedbackT } from '@/lib/useActionFeedbackT'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../../queries/runtimeSettings'
import type { RuntimeSetting } from '../../types/runtimeSettings'
import {
  formatOverride,
  parseOverride,
  validEmail,
  validOverride,
  type Override,
} from './gitBotIdentityEntries'

const KEY_NAME = 'git.author_name'
const KEY_EMAIL = 'git.author_email'
const KEY_OVERRIDES = 'git.author_overrides'
const KEYS = [KEY_NAME, KEY_EMAIL, KEY_OVERRIDES] as const

function textValue(s: RuntimeSetting | undefined): string {
  return typeof s?.value === 'string' ? s.value : ''
}

function listValue(s: RuntimeSetting | undefined): string[] {
  return Array.isArray(s?.value) ? s.value : []
}

function Form({ settings }: Readonly<{ settings: RuntimeSetting[] }>) {
  const { t } = useTranslation('gitBotIdentity')
  const tf = useActionFeedbackT()
  const save = useSetRuntimeSetting()
  const byKey = new Map(settings.map((s) => [s.key, s]))
  const storedName = textValue(byKey.get(KEY_NAME))
  const storedEmail = textValue(byKey.get(KEY_EMAIL))
  const storedOverrides = listValue(byKey.get(KEY_OVERRIDES))

  const [name, setName] = useState(storedName)
  const [email, setEmail] = useState(storedEmail)
  const [rows, setRows] = useState<Override[]>(() =>
    storedOverrides.flatMap((e) => parseOverride(e) ?? []),
  )
  const [draft, setDraft] = useState<Override>({
    repo: '',
    name: '',
    email: '',
  })
  const [error, setError] = useState('')

  const serialized = rows.map(formatOverride)
  const dirty =
    name.trim() !== storedName ||
    email.trim() !== storedEmail ||
    serialized.join('\n') !== storedOverrides.join('\n')
  const valid = name.trim() !== '' && validEmail(email)

  async function onSave() {
    setError('')
    try {
      if (name.trim() !== storedName) {
        await save.mutateAsync({ key: KEY_NAME, value: name.trim() })
      }
      if (email.trim() !== storedEmail) {
        await save.mutateAsync({ key: KEY_EMAIL, value: email.trim() })
      }
      if (serialized.join('\n') !== storedOverrides.join('\n')) {
        await save.mutateAsync({ key: KEY_OVERRIDES, value: serialized })
      }
      toast.add({ title: tf('gitIdentitySaved'), type: 'success' })
    } catch (err) {
      setError(err instanceof Error ? err.message : t('saveFailed'))
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end gap-3">
        <label className="space-y-1 text-xs text-muted-foreground">
          {t('name')}
          <Input
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="h-8 w-52"
          />
        </label>
        <label className="space-y-1 text-xs text-muted-foreground">
          {t('email')}
          <Input
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            className="h-8 w-72"
          />
        </label>
      </div>

      <div className="space-y-2">
        <p className="text-xs font-medium">{t('overrides')}</p>
        {rows.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('noOverrides')}</p>
        ) : (
          <ul className="space-y-1">
            {rows.map((row, i) => (
              <li
                key={row.repo}
                className="flex flex-wrap items-center gap-2 text-xs"
              >
                <span className="font-mono">{row.repo}</span>
                <span className="text-muted-foreground">
                  {row.name} &lt;{row.email}&gt;
                </span>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => setRows(rows.filter((_, j) => j !== i))}
                >
                  {t('remove')}
                </Button>
              </li>
            ))}
          </ul>
        )}
        <div className="flex flex-wrap items-end gap-2">
          <Input
            aria-label={t('repo')}
            placeholder={t('repoPlaceholder')}
            value={draft.repo}
            onChange={(e) => setDraft({ ...draft, repo: e.target.value })}
            className="h-8 w-44"
          />
          <Input
            aria-label={t('name')}
            placeholder={t('name')}
            value={draft.name}
            onChange={(e) => setDraft({ ...draft, name: e.target.value })}
            className="h-8 w-40"
          />
          <Input
            aria-label={t('email')}
            placeholder={t('email')}
            value={draft.email}
            onChange={(e) => setDraft({ ...draft, email: e.target.value })}
            className="h-8 w-56"
          />
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={
              !validOverride(draft) ||
              rows.some(
                (r) => r.repo.toLowerCase() === draft.repo.trim().toLowerCase(),
              )
            }
            onClick={() => {
              setRows([...rows, { ...draft, repo: draft.repo.trim() }])
              setDraft({ repo: '', name: '', email: '' })
            }}
          >
            {t('add')}
          </Button>
        </div>
      </div>

      <div className="flex items-center gap-3">
        <Button
          type="button"
          size="sm"
          disabled={!dirty || !valid || save.isPending}
          onClick={() => void onSave()}
        >
          {t('save')}
        </Button>
        {error ? (
          <p role="alert" className="text-xs text-tone-danger">
            {error}
          </p>
        ) : null}
      </div>
    </div>
  )
}

// The author Levelrail uses when it commits to a connected repository, with a per repo override.
export function GitBotIdentityCard() {
  const { t } = useTranslation('gitBotIdentity')
  const query = useRuntimeSettings(KEYS)
  const settings = query.data?.settings

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <BotGlassIcon className="size-4" aria-hidden="true" />
          {t('title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">{t('description')}</p>
      </CardHeader>
      <CardContent>
        {query.error ? (
          <p role="alert" className="text-xs text-tone-danger">
            {query.error.message}
          </p>
        ) : null}
        {settings ? (
          <Form
            // Remount when the stored values change so the inputs follow a save.
            key={JSON.stringify(settings.map((s) => s.value))}
            settings={settings}
          />
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 47775a37cee9
