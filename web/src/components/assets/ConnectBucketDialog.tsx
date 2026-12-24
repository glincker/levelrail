import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { PresetCards } from '../schedule/PresetCards'
import { RecommendFirstShell } from '../schedule/RecommendFirstShell'
import { ASSET_PRESETS, matchAssetPreset } from '../../lib/assetBucketPresets'
import { useStorageDestinationsOptional } from '../../queries/storage'
import { useCreateAssetBucket } from '../../queries/assets'
import type { AssetServingMode } from '../../types/assets'

const NAME_RE = /^[a-z0-9][a-z0-9-]{0,61}[a-z0-9]$/

export function ConnectBucketDialog({
  onCreated,
}: Readonly<{ onCreated?: (id: string) => void }>) {
  const t = useUntypedNamespaceT('assets')
  const [customizeOpen, setCustomizeOpen] = useState(false)
  const [open, setOpen] = useState(false)
  const destinations = (useStorageDestinationsOptional().data ?? []).filter(
    (d) => d.kind === 's3',
  )
  const create = useCreateAssetBucket()
  const [name, setName] = useState('')
  const [targetId, setTargetId] = useState('')
  const [prefix, setPrefix] = useState('')
  const [isPublic, setIsPublic] = useState(false)
  const [mode, setMode] = useState<AssetServingMode>('direct')
  const [publicBaseUrl, setPublicBaseUrl] = useState('')
  const [cdnBaseUrl, setCdnBaseUrl] = useState('')
  const [confirmName, setConfirmName] = useState('')
  const effectiveTarget = targetId || destinations[0]?.id || ''

  function reset() {
    setName('')
    setTargetId('')
    setPrefix('')
    setIsPublic(false)
    setMode('direct')
    setPublicBaseUrl('')
    setCdnBaseUrl('')
    setConfirmName('')
    setCustomizeOpen(false)
    create.reset()
  }

  function onOpenChange(next: boolean) {
    setOpen(next)
    if (!next) reset()
  }

  const activePreset = matchAssetPreset(isPublic, mode)
  function choosePreset(id: string) {
    const p = ASSET_PRESETS.find((x) => x.id === id)
    if (!p) return
    setIsPublic(p.isPublic)
    setMode(p.mode)
  }

  const nameValid = NAME_RE.test(name)
  const cdnMissing = mode === 'cdn' && cdnBaseUrl.trim() === ''
  const confirmOk = !isPublic || confirmName === name
  const canSubmit =
    nameValid && effectiveTarget !== '' && !cdnMissing && confirmOk

  function submit() {
    create.mutate(
      {
        name,
        target_id: effectiveTarget,
        prefix: prefix.trim() || undefined,
        visibility: isPublic ? 'public' : 'private',
        serving_mode: mode,
        public_base_url: publicBaseUrl.trim() || undefined,
        cdn_base_url: mode === 'cdn' ? cdnBaseUrl.trim() : undefined,
        confirm_name: isPublic ? confirmName : undefined,
      },
      {
        onSuccess: (bucket) => {
          toast.add({ title: t('connect.created'), type: 'success' })
          onOpenChange(false)
          onCreated?.(bucket.id)
        },
      },
    )
  }

  return (
    <>
      <Button
        onClick={() => {
          onOpenChange(true)
        }}
      >
        <PlusGlassIcon size="1.4em" aria-hidden="true" />
        {t('connect.button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={onOpenChange}
        size="md"
        title={t('connect.title')}
        subtitle={t('connect.description')}
        focusBody
      >
        <div className="grid gap-4">
          {destinations.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('connect.noDestination')}{' '}
              <Link to="/settings/storage" className="underline">
                {t('connect.addDestination')}
              </Link>
            </p>
          ) : (
            <div className="space-y-3">
              <RecommendFirstShell
                bare
                label={t('connect.title')}
                advancedOpen={customizeOpen}
                onAdvancedChange={setCustomizeOpen}
                advancedLabel={t('connect.customize')}
                onSubmit={() => undefined}
                recommended={
                  <div className="space-y-3">
                    <div className="grid gap-3 sm:grid-cols-2">
                      <div className="space-y-1.5">
                        <Label htmlFor="asset-destination">
                          {t('connect.destination')}
                        </Label>
                        <Select
                          value={effectiveTarget}
                          onValueChange={(v) => {
                            if (v) setTargetId(v)
                          }}
                        >
                          <SelectTrigger
                            id="asset-destination"
                            className="w-full"
                          >
                            <SelectValue
                              placeholder={t('connect.destinationPlaceholder')}
                            />
                          </SelectTrigger>
                          <SelectContent>
                            {destinations.map((d) => (
                              <SelectItem key={d.id} value={d.id}>
                                {d.name} ({d.bucket})
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                      <div className="space-y-1.5">
                        <Label htmlFor="asset-name">{t('connect.name')}</Label>
                        <Input
                          id="asset-name"
                          value={name}
                          aria-invalid={name !== '' && !nameValid}
                          aria-describedby="asset-name-hint"
                          onChange={(e) => {
                            setName(e.target.value)
                          }}
                        />
                        <p
                          id="asset-name-hint"
                          className="text-xs text-muted-foreground"
                        >
                          {t('connect.nameHint')}
                        </p>
                      </div>
                    </div>
                    <PresetCards
                      ariaLabel={t('connect.presets.label')}
                      value={activePreset ?? ''}
                      onChange={choosePreset}
                      className="grid-cols-1 sm:grid-cols-3 lg:grid-cols-3"
                      cards={ASSET_PRESETS.map((p) => ({
                        id: p.id,
                        label: t(`connect.presets.${p.id}.label`),
                        caption: t(`connect.presets.${p.id}.caption`),
                      }))}
                    />
                    {mode === 'cdn' ? (
                      <div className="space-y-1.5">
                        <Label htmlFor="asset-cdn">
                          {t('connect.cdnBaseUrl')}
                        </Label>
                        <Input
                          id="asset-cdn"
                          value={cdnBaseUrl}
                          placeholder="https://cdn.example.com"
                          onChange={(e) => {
                            setCdnBaseUrl(e.target.value)
                          }}
                        />
                      </div>
                    ) : null}
                    {isPublic ? (
                      <div className="space-y-1.5">
                        <Label htmlFor="asset-confirm">
                          {t('connect.confirmName')}
                        </Label>
                        <Input
                          id="asset-confirm"
                          value={confirmName}
                          autoComplete="off"
                          onChange={(e) => {
                            setConfirmName(e.target.value)
                          }}
                        />
                      </div>
                    ) : null}
                  </div>
                }
                advanced={
                  <div className="space-y-3">
                    <div className="grid gap-3 sm:grid-cols-2">
                      <div className="space-y-1.5">
                        <Label htmlFor="asset-prefix">
                          {t('connect.prefix')}
                        </Label>
                        <Input
                          id="asset-prefix"
                          value={prefix}
                          placeholder="uploads/"
                          aria-describedby="asset-prefix-hint"
                          onChange={(e) => {
                            setPrefix(e.target.value)
                          }}
                        />
                        <p
                          id="asset-prefix-hint"
                          className="text-xs text-muted-foreground"
                        >
                          {t('connect.prefixHint')}
                        </p>
                      </div>
                      <div className="space-y-1.5">
                        <Label htmlFor="asset-serving">
                          {t('connect.serving')}
                        </Label>
                        <Select
                          value={mode}
                          onValueChange={(v) => {
                            if (v === 'direct' || v === 'cdn') setMode(v)
                          }}
                        >
                          <SelectTrigger id="asset-serving" className="w-full">
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="direct">
                              {t('connect.direct')}
                            </SelectItem>
                            <SelectItem value="cdn">
                              {t('connect.cdn')}
                            </SelectItem>
                          </SelectContent>
                        </Select>
                      </div>
                    </div>
                    <div className="flex items-center justify-between gap-3">
                      <Label htmlFor="asset-public">
                        {t('connect.public')}
                      </Label>
                      <Switch
                        id="asset-public"
                        checked={isPublic}
                        onCheckedChange={setIsPublic}
                      />
                    </div>
                    {isPublic ? (
                      <div className="space-y-1.5">
                        <Label htmlFor="asset-public-url">
                          {t('connect.publicBaseUrl')}
                        </Label>
                        <Input
                          id="asset-public-url"
                          value={publicBaseUrl}
                          placeholder="https://assets.example.com"
                          onChange={(e) => {
                            setPublicBaseUrl(e.target.value)
                          }}
                        />
                      </div>
                    ) : null}
                  </div>
                }
              />
              {create.isError ? (
                <p role="alert" className="text-sm text-destructive">
                  {t('connect.failed')}: {create.error.message}
                </p>
              ) : null}
            </div>
          )}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                onOpenChange(false)
              }}
            >
              {t('connect.cancel')}
            </Button>
            <Button
              type="button"
              disabled={!canSubmit || create.isPending}
              onClick={submit}
            >
              {create.isPending ? t('connect.submitting') : t('connect.submit')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
