import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import {
  DEVICE_KINDS,
  useDeleteNetworkDevice,
  useSaveNetworkDevice,
  type DeviceKind,
  type NetworkDevice,
} from '../../queries/networkDevices'
import { AssetRecordCard } from '../assetRecords/AssetRecordCard'

export function NetworkDeviceDialog({
  current,
  onClose,
}: Readonly<{ current?: NetworkDevice; onClose: () => void }>) {
  const { t } = useTranslation('homelab')
  const formId = useId()
  const save = useSaveNetworkDevice(current?.id)
  const remove = useDeleteNetworkDevice()
  const [confirming, setConfirming] = useState(false)
  const [form, setForm] = useState({
    name: current?.name ?? '',
    address: current?.address ?? '',
    kind: current?.kind ?? 'router',
    admin_url: current?.admin_url ?? '',
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate(
      { ...form, admin_url: form.admin_url.trim() || undefined },
      { onSuccess: onClose },
    )
  }

  const text = (
    key: 'name' | 'address' | 'admin_url',
    props: React.ComponentProps<'input'>,
  ) => (
    <Field>
      <FieldLabel>{t(`device.${key}`)}</FieldLabel>
      <Input
        {...props}
        value={form[key]}
        onChange={(e) => setForm((f) => ({ ...f, [key]: e.target.value }))}
      />
    </Field>
  )

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t(current ? 'device.editTitle' : 'device.addTitle')}
      subtitle={t('device.subtitle')}
    >
      <form id={formId} onSubmit={submit} className="flex flex-col gap-3">
        {text('name', { required: true, maxLength: 80, autoComplete: 'off' })}
        {text('address', {
          required: true,
          placeholder: '192.168.1.1',
          autoComplete: 'off',
          spellCheck: false,
        })}
        <p className="text-xs text-muted-foreground">
          {t('device.addressHint')}
        </p>
        <Field>
          <FieldLabel>{t('device.kind')}</FieldLabel>
          <NativeSelect
            value={form.kind}
            onChange={(e) =>
              setForm((f) => ({ ...f, kind: e.target.value as DeviceKind }))
            }
          >
            {DEVICE_KINDS.map((kind) => (
              <option key={kind} value={kind}>
                {t(`kind.${kind}`)}
              </option>
            ))}
          </NativeSelect>
        </Field>
        {text('admin_url', { type: 'url', placeholder: 'http://192.168.1.1' })}
        {save.error ? <FieldError>{save.error.message}</FieldError> : null}
      </form>
      {current ? <AssetRecordCard kind="device" id={current.id} /> : null}
      <ModalFooter>
        {current ? (
          <Button
            type="button"
            variant="destructive"
            onClick={() => setConfirming(true)}
          >
            {t('device.remove')}
          </Button>
        ) : null}
        <Button type="button" variant="outline" onClick={onClose}>
          {t('device.cancel')}
        </Button>
        <Button type="submit" form={formId} disabled={save.isPending}>
          {t(save.isPending ? 'checking' : 'device.save')}
        </Button>
      </ModalFooter>
      {current ? (
        <ConfirmDialog
          open={confirming}
          onOpenChange={setConfirming}
          tone="destructive"
          title={t('device.removeTitle', { name: current.name })}
          description={t('device.removeBody')}
          confirmLabel={t('device.remove')}
          pending={remove.isPending}
          error={remove.error?.message}
          onConfirm={() => remove.mutate(current.id, { onSuccess: onClose })}
        />
      ) : null}
    </ModalShell>
  )
}
