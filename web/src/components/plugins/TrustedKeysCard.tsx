import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { LoadError } from '@/components/LoadError'
import { Button } from '@/components/ui/button'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { toast } from '@/components/ui/toast'
import {
  useAddPluginKey,
  usePluginKeys,
  type PluginKey,
} from '../../queries/plugins'
import {
  usePluginKeyUses,
  useRemovePluginKeyConfirmed,
} from '../../queries/pluginDiagnostics'
import { formatDateTime } from '@/lib/formatDate'

export function TrustedKeysCard() {
  const { t } = useTranslation([
    'plugins',
    'settingsSections',
    'pluginProblems',
  ])
  const { data, error, refetch } = usePluginKeys()
  const keys = data ?? []
  const failed = data === undefined && Boolean(error)
  const add = useAddPluginKey()
  const remove = useRemovePluginKeyConfirmed()
  const [name, setName] = useState('')
  const [publicKey, setPublicKey] = useState('')
  const [target, setTarget] = useState<PluginKey | null>(null)
  const uses = usePluginKeyUses(target?.key_id ?? null)
  const impact = () => {
    if (uses.error) return t('keyCheckFailed', { ns: 'pluginProblems' })
    if (!uses.data) return t('keyChecking', { ns: 'pluginProblems' })
    if (uses.data.plugins.length === 0)
      return t('keyUnused', { ns: 'pluginProblems' })
    return t('keyStops', {
      ns: 'pluginProblems',
      count: uses.data.plugins.length,
      names: uses.data.plugins.map((p) => p.name).join(', '),
    })
  }

  return (
    <SettingsSection
      id="plugin-trusted-keys"
      icon={<KeyGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('keys.title')}
      description={t('keys.description')}
      // No summary on failure keeps the section open and never reads as 0 keys.
      summary={
        failed
          ? undefined
          : t('pluginsPage.sections.keysSummary', {
              ns: 'settingsSections',
              count: keys.length,
            })
      }
      modified={keys.length > 0}
      keywords={t('pluginsPage.sections.keysKeywords', {
        ns: 'settingsSections',
      })}
    >
      <div className="space-y-4 p-4">
        {failed ? (
          <LoadError error={error} onRetry={() => void refetch()} />
        ) : keys.length === 0 ? (
          <EmptyState
            className="gap-2 border-0 bg-transparent py-4"
            icon={<KeyGlassIcon className="size-6" />}
            title={t('keys.emptyTitle')}
            description={t('keys.emptyDescription')}
          />
        ) : (
          <Table aria-label={t('a11y.tables.trustedKeys', { ns: 'common' })}>
            <TableHeader>
              <TableRow>
                <TableHead>{t('keys.colName')}</TableHead>
                <TableHead>{t('keys.colKeyId')}</TableHead>
                <TableHead>{t('keys.colAdded')}</TableHead>
                <TableHead className="text-right">
                  <span className="sr-only">{t('keys.remove')}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {keys.map((k) => (
                <TableRow key={k.key_id}>
                  <TableCell className="font-medium">{k.name}</TableCell>
                  <TableCell>
                    <code className="text-xs break-all">{k.key_id}</code>
                  </TableCell>
                  <TableCell>{formatDateTime(new Date(k.added_at))}</TableCell>
                  <TableCell className="text-right">
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => setTarget(k)}
                    >
                      {t('keys.remove')}
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
        <form
          className="grid gap-3 sm:grid-cols-[1fr_2fr_auto] sm:items-end"
          onSubmit={(e) => {
            e.preventDefault()
            add.mutate(
              { name: name.trim(), public_key: publicKey.trim() },
              {
                onSuccess: () => {
                  toast.add({ type: 'success', title: t('keys.added') })
                  setName('')
                  setPublicKey('')
                },
              },
            )
          }}
        >
          <Field>
            <FieldLabel htmlFor="key-name">{t('keys.name')}</FieldLabel>
            <Input
              id="key-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="key-public">{t('keys.publicKey')}</FieldLabel>
            <Input
              id="key-public"
              value={publicKey}
              onChange={(e) => setPublicKey(e.target.value)}
              spellCheck={false}
              className="font-mono text-xs"
            />
          </Field>
          <Button
            type="submit"
            disabled={!name.trim() || !publicKey.trim() || add.isPending}
          >
            {add.isPending ? t('keys.adding') : t('keys.add')}
          </Button>
        </form>
        {add.error ? (
          <p role="alert" className="text-sm text-destructive">
            {add.error.message}
          </p>
        ) : null}
      </div>
      <ConfirmDialog
        open={target !== null}
        onOpenChange={(open) => {
          if (!open) setTarget(null)
        }}
        title={t('keys.removeTitle', { name: target?.name ?? '' })}
        description={
          <>
            {t('keys.removeDescription')}
            <span className="mt-2 block break-words">{impact()}</span>
          </>
        }
        confirmLabel={t('keys.remove')}
        tone="destructive"
        pending={remove.isPending}
        confirmDisabled={!uses.data}
        error={remove.error?.message ?? null}
        onConfirm={() => {
          if (!target || !uses.data) return
          remove.mutate(
            { keyId: target.key_id, fingerprint: uses.data.fingerprint },
            {
              onSuccess: () => {
                toast.add({ type: 'success', title: t('keys.removed') })
                setTarget(null)
              },
            },
          )
        }}
      />
    </SettingsSection>
  )
}
