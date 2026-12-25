import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { useRedisWrite } from '../../queries/redisWrite'
import type { RedisValue } from '../../types/databaseViewer'

const UNIT_SECONDS = { seconds: 1, minutes: 60, hours: 3600, days: 86400 }
type Unit = keyof typeof UNIT_SECONDS
const UNITS = Object.keys(UNIT_SECONDS) as Unit[]

/** The full text of a string value, or null when an edit could damage it. */
function editableText(value: RedisValue): string | null {
  if (value.type !== 'string' || value.subtype || value.truncated) return null
  const text = value.lines.join('\n')
  // Fewer or more bytes than stored means the value was cut or is not text.
  // A textarea rewrites CRLF, so those values are left alone too.
  if (new TextEncoder().encode(text).length !== value.size) return null
  return text.includes('\r') ? null : text
}

interface ModalProps {
  databaseName: string
  keyName: string
  onClose: () => void
}

function ExpiryModal({
  databaseName,
  keyName,
  ttl,
  onClose,
}: Readonly<ModalProps & { ttl: number }>) {
  const { t } = useTranslation('redisExplorer')
  const write = useRedisWrite(databaseName)
  const [amount, setAmount] = useState(ttl > 0 ? String(ttl) : '1')
  const [unit, setUnit] = useState<Unit>(ttl > 0 ? 'seconds' : 'hours')
  const seconds = Number(amount) * UNIT_SECONDS[unit]
  const valid = Number.isSafeInteger(seconds) && seconds > 0

  return (
    <ModalShell
      open
      onOpenChange={onClose}
      size="sm"
      title={t('expiry.title')}
      subtitle={keyName}
      focusBody
    >
      <form
        className="grid gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (!valid) return
          write.mutate(
            { action: 'expire', key: keyName, ttl_seconds: seconds },
            { onSuccess: onClose },
          )
        }}
      >
        <div className="flex items-end gap-2">
          <label className="flex-1 space-y-1 text-sm">
            <span>{t('expiry.amount')}</span>
            <Input
              type="number"
              min={1}
              step={1}
              required
              value={amount}
              onChange={(e) => {
                setAmount(e.target.value)
              }}
            />
          </label>
          <NativeSelect
            aria-label={t('expiry.unit')}
            value={unit}
            onChange={(e) => {
              setUnit(UNITS.find((u) => u === e.target.value) ?? 'seconds')
            }}
          >
            {UNITS.map((u) => (
              <option key={u} value={u}>
                {t(`expiry.units.${u}`)}
              </option>
            ))}
          </NativeSelect>
        </div>
        <p className="text-xs text-muted-foreground">{t('expiry.note')}</p>
        {write.error ? (
          <p className="text-sm text-destructive" role="alert">
            {write.error.message}
          </p>
        ) : null}
        <ModalFooter>
          {ttl >= 0 ? (
            <Button
              type="button"
              variant="outline"
              disabled={write.isPending}
              onClick={() => {
                write.mutate(
                  { action: 'persist', key: keyName },
                  { onSuccess: onClose },
                )
              }}
            >
              {t('expiry.remove')}
            </Button>
          ) : null}
          <Button type="submit" disabled={!valid || write.isPending}>
            {t('expiry.save')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

function EditModal({
  databaseName,
  keyName,
  text,
  onClose,
}: Readonly<ModalProps & { text: string }>) {
  const { t } = useTranslation('redisExplorer')
  const write = useRedisWrite(databaseName)
  // The value as opened: a later refetch must not hide someone else's change.
  const [original] = useState(text)
  const [draft, setDraft] = useState(text)
  const fieldId = useId()

  return (
    <ModalShell
      open
      onOpenChange={onClose}
      size="lg"
      title={t('edit.title')}
      subtitle={keyName}
      keepOpenOnOutsidePress
      focusBody
    >
      <form
        className="grid gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          write.mutate(
            {
              action: 'set',
              key: keyName,
              value: draft,
              expected: original,
            },
            { onSuccess: onClose },
          )
        }}
      >
        <label htmlFor={fieldId} className="text-sm">
          {t('edit.label')}
        </label>
        <Textarea
          id={fieldId}
          className="min-h-48 font-mono text-xs"
          spellCheck={false}
          value={draft}
          onChange={(e) => {
            setDraft(e.target.value)
          }}
        />
        <p className="text-xs text-muted-foreground">{t('edit.note')}</p>
        {write.error ? (
          <p className="text-sm text-destructive" role="alert">
            {write.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('edit.cancel')}
          </Button>
          <Button
            type="submit"
            disabled={draft === original || write.isPending}
          >
            {t('edit.save')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

/** Changes to one key. Rendered only while writes are unlocked; the server checks root and the database name again. */
export default function RedisKeyActions({
  databaseName,
  keyName,
  value,
  onDeleted,
}: Readonly<{
  databaseName: string
  keyName: string
  value: RedisValue
  onDeleted: () => void
}>) {
  const { t } = useTranslation('redisExplorer')
  const [open, setOpen] = useState<'delete' | 'expiry' | 'edit' | null>(null)
  const remove = useRedisWrite(databaseName)
  const text = editableText(value)
  const close = () => {
    setOpen(null)
  }

  return (
    <div className="space-y-1.5">
      <div className="flex flex-wrap gap-1.5">
        {text !== null ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              setOpen('edit')
            }}
          >
            {t('edit.open')}
          </Button>
        ) : null}
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            setOpen('expiry')
          }}
        >
          {t('expiry.open')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="destructive"
          onClick={() => {
            remove.reset()
            setOpen('delete')
          }}
        >
          {t('delete.open')}
        </Button>
      </div>
      {value.type === 'string' && text === null ? (
        <p className="text-xs text-muted-foreground">{t('edit.blocked')}</p>
      ) : null}

      {open === 'edit' && text !== null ? (
        <EditModal
          databaseName={databaseName}
          keyName={keyName}
          text={text}
          onClose={close}
        />
      ) : null}
      {open === 'expiry' ? (
        <ExpiryModal
          databaseName={databaseName}
          keyName={keyName}
          ttl={value.ttl}
          onClose={close}
        />
      ) : null}
      <ConfirmDialog
        open={open === 'delete'}
        onOpenChange={close}
        tone="destructive"
        title={t('delete.title')}
        description={
          <span className="break-all">
            {t('delete.description', { key: keyName })}
          </span>
        }
        confirmLabel={t('delete.confirm')}
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          remove.mutate(
            { action: 'delete', key: keyName },
            {
              onSuccess: () => {
                close()
                onDeleted()
              },
            },
          )
        }}
      />
    </div>
  )
}
