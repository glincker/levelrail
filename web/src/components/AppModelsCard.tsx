import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlugGlassIcon, SparklesGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { DisconnectConnectionDialog } from './ConnectionCard'
import {
  useAppModels,
  useAttachAppModel,
  useDetachAppModel,
  type AppModel,
} from '../queries/appModels'
import { useModels } from '../queries/models'

const DEFAULT_PREFIX = 'MODEL'
const PREFIX_PATTERN = /^[A-Z][A-Z0-9_]{0,39}$/

function AppModelRow({
  item,
  pending,
  onDetach,
}: Readonly<{
  item: AppModel
  pending: boolean
  onDetach: (model: string) => void
}>) {
  const { t } = useTranslation('models')
  const [confirmOpen, setConfirmOpen] = useState(false)

  return (
    <div className="flex flex-wrap items-start justify-between gap-4 rounded-lg border border-border p-3">
      <div className="flex items-start gap-2">
        <PlugGlassIcon
          className="mt-0.5 size-5 shrink-0 text-muted-foreground"
          aria-hidden="true"
        />
        <div className="space-y-1">
          <p className="break-all text-sm font-medium text-foreground">
            {item.model} ({item.model_ref})
          </p>
          <code className="block break-all font-mono text-sm text-muted-foreground">
            {item.env_vars.join(', ')}
          </code>
          <code className="block break-all font-mono text-sm text-muted-foreground">
            {item.base_url}
          </code>
        </div>
      </div>
      <DisconnectConnectionDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={t('appCard.detachTitle')}
        description={t('appCard.detachDescription', { model: item.model })}
        pending={pending}
        actionLabel={t('appCard.detach')}
        pendingLabel={t('appCard.detaching')}
        onConfirm={() => {
          onDetach(item.model)
          setConfirmOpen(false)
        }}
      />
    </div>
  )
}

export function AppModelsCard({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('models')
  const [selected, setSelected] = useState('')
  const [prefix, setPrefix] = useState('')

  const attachedQuery = useAppModels(appName)
  const modelsQuery = useModels()
  const attach = useAttachAppModel(appName)
  const detach = useDetachAppModel(appName)

  const prefixInvalid = prefix !== '' && !PREFIX_PATTERN.test(prefix)
  const attached = attachedQuery.data ?? []
  const candidates = (modelsQuery.data ?? []).filter(
    (m) => !attached.some((a) => a.model === m.name),
  )

  // The only candidate is preselected; attaching still takes a click.
  const chosen = candidates.some((m) => m.name === selected)
    ? selected
    : candidates.length === 1
      ? (candidates[0]?.name ?? '')
      : ''

  function handleAttach() {
    if (!chosen || prefixInvalid) {
      return
    }
    attach.mutate(
      { model: chosen, envPrefix: prefix || undefined },
      {
        onSuccess: (result) => {
          setSelected('')
          setPrefix('')
          toast.add({
            title: t('appCard.attached'),
            description: t('appCard.attachedDescription', {
              vars: result.env_vars.join(', '),
            }),
            type: 'success',
          })
        },
        onError: (error) => {
          toast.add({
            title: t('appCard.attachFailed'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  function handleDetach(model: string) {
    detach.mutate(model, {
      onSuccess: () => {
        toast.add({ title: t('appCard.detached'), type: 'success' })
      },
      onError: (error) => {
        toast.add({
          title: t('appCard.detachFailed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('appCard.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        {attachedQuery.isError ? (
          <p className="text-sm text-destructive">
            {attachedQuery.error.message}
          </p>
        ) : null}
        {attached.length > 0 ? (
          <div className="space-y-2">
            {attached.map((item) => (
              <AppModelRow
                key={item.model}
                item={item}
                pending={detach.isPending && detach.variables === item.model}
                onDetach={handleDetach}
              />
            ))}
          </div>
        ) : (
          <p className="text-sm text-muted-foreground">{t('appCard.empty')}</p>
        )}

        <div className="border-t border-border pt-4">
          {candidates.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {modelsQuery.isError
                ? t('appCard.noAccess')
                : t('appCard.noModels')}
            </p>
          ) : (
            <Field>
              <FieldLabel htmlFor="app-model-select">
                {t('appCard.attachLabel')}
              </FieldLabel>
              <div className="flex flex-wrap items-center gap-2">
                <Select
                  value={chosen}
                  onValueChange={(value) => {
                    if (value) {
                      setSelected(value)
                    }
                  }}
                >
                  <SelectTrigger
                    id="app-model-select"
                    className="min-w-48 flex-1"
                  >
                    <SelectValue placeholder={t('appCard.choose')} />
                  </SelectTrigger>
                  <SelectContent>
                    {candidates.map((m) => (
                      <SelectItem key={m.name} value={m.name}>
                        {m.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Input
                  className="w-40"
                  value={prefix}
                  onChange={(e) => setPrefix(e.target.value.toUpperCase())}
                  aria-invalid={prefixInvalid}
                  placeholder={DEFAULT_PREFIX}
                  aria-label={t('appCard.prefixLabel')}
                />
                <Button
                  type="button"
                  size="sm"
                  disabled={attach.isPending || !chosen || prefixInvalid}
                  onClick={handleAttach}
                >
                  <SparklesGlassIcon className="size-5" aria-hidden="true" />
                  {attach.isPending
                    ? t('appCard.attaching')
                    : t('appCard.attach')}
                </Button>
              </div>
              {prefixInvalid ? (
                <p className="text-sm text-destructive" role="alert">
                  {t('appCard.prefixRule')}
                </p>
              ) : null}
              <FieldDescription>{t('appCard.hint')}</FieldDescription>
            </Field>
          )}
        </div>
      </CardContent>
    </Card>
  )
}

// ref: 0e5b4e119ed6
