import { useId, useRef, useState, type ChangeEvent } from 'react'
import {
  ArrowDownGlassIcon,
  ArrowUpGlassIcon,
  PlusGlassIcon,
  TrashGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import { useUnsavedGuard } from '../../hooks/useUnsavedGuard'
import { useTextFilePick } from '../../hooks/useTextFilePick'
import { useSaveBuildSettings } from './queries'
import {
  byteLength,
  moveItem,
  patchesPayload,
  toDrafts,
  type PatchDraft,
} from './buildPatchesForm'
import type { BuildSettings } from './buildSettingsForm'

// Dockerfile override and ordered source patches; both apply to Dockerfile builds only.
export function BuildPatchesEditor({
  appName,
  settings,
}: {
  appName: string
  settings: BuildSettings
}) {
  const t = useUntypedNamespaceT('buildPatches')
  const uid = useId()
  const canWrite = useCanWriteSensitive()
  const save = useSaveBuildSettings(appName)
  const overrideFile = useRef<HTMLInputElement>(null)
  const patchFiles = useRef<HTMLInputElement>(null)
  const overridePick = useTextFilePick()
  const patchPick = useTextFilePick()
  const [override, setOverride] = useState(settings.dockerfile_override ?? '')
  const [drafts, setDrafts] = useState<PatchDraft[]>(() =>
    toDrafts(settings.patches),
  )
  const [nextKey, setNextKey] = useState(
    () => (settings.patches ?? []).length + 1,
  )
  const payload = patchesPayload(override, drafts, settings)
  const dirty = Object.keys(payload).length > 0
  const guard = useUnsavedGuard(
    dirty && canWrite && settings.builder === 'dockerfile',
  )

  if (settings.builder !== 'dockerfile') {
    return (
      <p className="text-xs text-muted-foreground">{t('dockerfileOnly')}</p>
    )
  }

  const overrideMax = settings.override_max_bytes ?? 0
  const countMax = settings.patch_max_count ?? 0
  const bytesMax = settings.patch_max_bytes ?? 0
  const overrideBytes = byteLength(override)
  const overrideOver = overrideMax > 0 && overrideBytes > overrideMax
  const countOver = countMax > 0 && drafts.length > countMax
  const names = drafts.map((d) => d.name.trim())
  const nameBad = (d: PatchDraft) =>
    d.name.trim() === '' || names.filter((n) => n === d.name.trim()).length > 1
  const diffOver = (d: PatchDraft) =>
    bytesMax > 0 && byteLength(d.diff) > bytesMax
  const invalid =
    overrideOver ||
    countOver ||
    drafts.some((d) => nameBad(d) || d.diff.trim() === '' || diffOver(d))

  function addDraft(name: string, diff: string) {
    setDrafts((list) => [...list, { key: nextKey, name, diff }])
    setNextKey((k) => k + 1)
  }

  async function loadOverride(e: ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0]
    e.target.value = ''
    const text = await overridePick.read(file)
    if (text !== null) setOverride(text)
  }

  async function loadPatches(e: ChangeEvent<HTMLInputElement>) {
    const files = Array.from(e.target.files ?? [])
    e.target.value = ''
    const loaded = await patchPick.readMany(files)
    setDrafts((list) => [
      ...list,
      ...loaded.map((p, i) => ({
        name: p.name,
        diff: p.text,
        key: nextKey + i,
      })),
    ])
    setNextKey((k) => k + loaded.length)
  }

  function patchDraft(key: number, change: Partial<PatchDraft>) {
    setDrafts((list) =>
      list.map((d) => (d.key === key ? { ...d, ...change } : d)),
    )
  }

  function submit() {
    save.mutate(payload, {
      onSuccess: () => toast.add({ title: t('saved'), type: 'success' }),
      onError: (e) =>
        toast.add({
          title: t('failed'),
          description: e.message,
          type: 'error',
        }),
    })
  }

  return (
    <div className="space-y-2 border-t border-border pt-2">
      {guard}
      <p className="text-xs text-muted-foreground">
        {canWrite ? t('hint') : t('needsAbility')}
      </p>

      <div className="space-y-1.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Label htmlFor={`${uid}-override`}>{t('override')}</Label>
          <div className="flex items-center gap-2">
            <span
              className={
                overrideOver
                  ? 'text-xs text-destructive'
                  : 'text-xs text-muted-foreground'
              }
            >
              {t('bytes', { used: overrideBytes, max: overrideMax })}
            </span>
            {canWrite ? (
              <>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => overrideFile.current?.click()}
                >
                  <UploadGlassIcon className="size-4" />
                  {t('loadFile')}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={override === ''}
                  onClick={() => setOverride('')}
                >
                  {t('clear')}
                </Button>
              </>
            ) : null}
          </div>
        </div>
        <input
          ref={overrideFile}
          type="file"
          className="sr-only"
          tabIndex={-1}
          aria-label={t('loadFile')}
          onChange={(e) => void loadOverride(e)}
        />
        <Textarea
          id={`${uid}-override`}
          value={override}
          readOnly={!canWrite}
          onChange={(e) => setOverride(e.target.value)}
          placeholder={t('overridePlaceholder')}
          spellCheck={false}
          className="min-h-24 font-mono text-xs"
        />
        {overridePick.error ? (
          <p role="alert" className="text-xs text-destructive">
            {overridePick.error}
          </p>
        ) : null}
        {overrideOver ? (
          <p role="alert" className="text-xs text-destructive">
            {t('overrideTooBig')}
          </p>
        ) : null}
      </div>

      <div className="space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-medium">
            {t('patches')}
            <span className="ml-2 text-xs font-normal text-muted-foreground">
              {t('count', { used: drafts.length, max: countMax })}
            </span>
          </h3>
          {canWrite ? (
            <div className="flex items-center gap-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => addDraft(`patch-${nextKey}.diff`, '')}
              >
                <PlusGlassIcon className="size-4" />
                {t('addPasted')}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => patchFiles.current?.click()}
              >
                <UploadGlassIcon className="size-4" />
                {t('addFiles')}
              </Button>
              <input
                ref={patchFiles}
                type="file"
                multiple
                className="sr-only"
                tabIndex={-1}
                aria-label={t('addFiles')}
                onChange={(e) => void loadPatches(e)}
              />
            </div>
          ) : null}
        </div>
        {patchPick.error ? (
          <p role="alert" className="text-xs text-destructive">
            {patchPick.error}
          </p>
        ) : null}
        {countOver ? (
          <p role="alert" className="text-xs text-destructive">
            {t('tooMany', { max: countMax })}
          </p>
        ) : null}
        {drafts.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('none')}</p>
        ) : (
          <ol className="space-y-1.5">
            {drafts.map((d, i) => (
              <li
                key={d.key}
                className="space-y-1 rounded-lg border border-border p-1.5"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-xs text-muted-foreground">{i + 1}</span>
                  <Label htmlFor={`${uid}-n${d.key}`} className="sr-only">
                    {t('patchName', { n: i + 1 })}
                  </Label>
                  <Input
                    id={`${uid}-n${d.key}`}
                    value={d.name}
                    readOnly={!canWrite}
                    aria-invalid={nameBad(d)}
                    onChange={(e) =>
                      patchDraft(d.key, { name: e.target.value })
                    }
                    className="min-w-40 flex-1 font-mono text-xs"
                  />
                  <span
                    className={
                      diffOver(d)
                        ? 'text-xs text-destructive'
                        : 'text-xs text-muted-foreground'
                    }
                  >
                    {t('bytes', { used: byteLength(d.diff), max: bytesMax })}
                  </span>
                  {canWrite ? (
                    <>
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        disabled={i === 0}
                        aria-label={t('moveUp', { n: i + 1 })}
                        onClick={() => setDrafts((l) => moveItem(l, i, i - 1))}
                      >
                        <ArrowUpGlassIcon className="size-4" />
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        disabled={i === drafts.length - 1}
                        aria-label={t('moveDown', { n: i + 1 })}
                        onClick={() => setDrafts((l) => moveItem(l, i, i + 1))}
                      >
                        <ArrowDownGlassIcon className="size-4" />
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        aria-label={t('remove', { n: i + 1 })}
                        onClick={() =>
                          setDrafts((l) => l.filter((x) => x.key !== d.key))
                        }
                      >
                        <TrashGlassIcon className="size-4" />
                      </Button>
                    </>
                  ) : null}
                </div>
                <Label htmlFor={`${uid}-d${d.key}`} className="sr-only">
                  {t('patchDiff', { n: i + 1 })}
                </Label>
                <Textarea
                  id={`${uid}-d${d.key}`}
                  value={d.diff}
                  readOnly={!canWrite}
                  onChange={(e) => patchDraft(d.key, { diff: e.target.value })}
                  placeholder={t('diffPlaceholder')}
                  spellCheck={false}
                  className="min-h-20 font-mono text-xs"
                />
                {nameBad(d) ? (
                  <p role="alert" className="text-xs text-destructive">
                    {t('nameBad')}
                  </p>
                ) : null}
              </li>
            ))}
          </ol>
        )}
      </div>

      {canWrite ? (
        <Button
          type="button"
          size="sm"
          onClick={submit}
          disabled={!dirty || invalid || save.isPending}
        >
          {save.isPending ? t('saving') : t('save')}
        </Button>
      ) : null}
    </div>
  )
}

// ref: 674fbcffb9ba
