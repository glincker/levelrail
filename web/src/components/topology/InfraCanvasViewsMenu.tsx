import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BookmarkGlassIcon,
  PencilGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { toast, useUndoable } from '@/components/ui/toast'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { LAYER_IDS, type LayerState } from '../../lib/canvasLayers'
import type { Viewport } from '../../lib/infraCanvasLayout'
import {
  canvasViewsQueryOptions,
  useCanvasViewMutations,
  type CanvasView,
  type CanvasViewMapMode,
  type CanvasViewUsageMode,
} from '../../queries/canvasViews'
import { ClipReveal } from '@/components/ui/ClipReveal'

const NAME_MAX = 48
const SWITCH_SLOTS = 9
const DIGIT_CODE = /^Digit([1-9])$/

// Alt+1 to Alt+9 never collide with typing, so they stay off while a field has focus.
function typingTarget(el: EventTarget | null): boolean {
  return (
    el instanceof HTMLElement &&
    el.closest('input, textarea, select, [contenteditable="true"]') !== null
  )
}

// Saved camera, layers, map mode and usage layer. Read-only users switch views but never write.
export function InfraCanvasViewsMenu({
  projectId,
  readOnly: readOnlyProp,
  layers,
  mapMode,
  usageMode,
  getCamera,
  onApply,
}: {
  projectId: string
  readOnly: boolean
  layers: LayerState
  mapMode: CanvasViewMapMode
  usageMode: CanvasViewUsageMode
  getCamera: () => Viewport
  onApply: (view: CanvasView) => void
}) {
  const t = useUntypedNamespaceT('infraCanvas')
  // Same write gate as the canvas shell, so a known read-only user never sees save controls.
  const canWrite = useCanDeploy()
  const readOnly = readOnlyProp || !canWrite
  const list = useQuery(canvasViewsQueryOptions(projectId))
  const views = list.data?.views ?? []
  const muts = useCanvasViewMutations(projectId, list.data?.hash ?? '')
  const [open, setOpen] = useState(false)
  const [draft, setDraft] = useState<string | null>(null)
  const [renaming, setRenaming] = useState<string | null>(null)
  const [renameDraft, setRenameDraft] = useState('')
  const [note, setNote] = useState('')
  const { t: tc } = useTranslation('common')
  const undoable = useUndoable()
  const [hidden, setHidden] = useState<string[]>([])
  const shownViews = views.filter((v) => !hidden.includes(v.id))
  const viewsRef = useRef(shownViews)
  // The delete commits later, so it must send the hash current at that time.
  const removeRef = useRef(muts.remove.mutate)
  const applyRef = useRef(onApply)
  useEffect(() => {
    viewsRef.current = shownViews
    removeRef.current = muts.remove.mutate
    applyRef.current = onApply
  })

  const apply = (v: CanvasView) => {
    applyRef.current(v)
    setNote(t('views.applied', { name: v.name }))
  }

  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (!e.altKey || e.ctrlKey || e.metaKey || typingTarget(e.target)) return
      const m = DIGIT_CODE.exec(e.code)
      const v = m ? viewsRef.current[Number(m[1]) - 1] : undefined
      if (!v) return
      e.preventDefault()
      apply(v)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
    // apply only reads refs and stable setters.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const unhide = (id: string) => setHidden((h) => h.filter((x) => x !== id))
  const removeLater = (id: string) => {
    setHidden((h) => [...h, id])
    undoable({
      title: t('views.deleted'),
      undoLabel: tc('undo.action'),
      onCommit: () =>
        removeRef.current(id, {
          onSettled: () => unhide(id),
          onError: fail,
        }),
      onUndo: () => unhide(id),
    })
  }

  const placeholder = t('views.defaultName', { n: views.length + 1 })
  const fail = (err: unknown) =>
    toast.add({
      title: err instanceof Error ? err.message : t('views.failed'),
      type: 'error',
    })

  const save = (e: FormEvent) => {
    e.preventDefault()
    const name = (draft ?? placeholder).trim()
    if (name === '') return
    const cam = getCamera()
    muts.create.mutate(
      {
        name,
        camera: { x: cam.x, y: cam.y, zoom: Math.round(cam.scale * 100) / 100 },
        layers: LAYER_IDS.filter((id) => layers.layers[id]),
        show_empty: layers.showEmpty,
        map_mode: mapMode,
        usage_mode: usageMode,
      },
      {
        onSuccess: () => setDraft(null),
        onError: fail,
      },
    )
  }

  const commitRename = (e: FormEvent) => {
    e.preventDefault()
    const name = renameDraft.trim()
    if (renaming === null || name === '') return
    muts.rename.mutate(
      { id: renaming, name },
      { onSuccess: () => setRenaming(null), onError: fail },
    )
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            variant="ghost"
            size="sm"
            className="max-sm:h-11"
            aria-label={t('views.title')}
          />
        }
      >
        <BookmarkGlassIcon className="size-4" aria-hidden="true" />
        <span className="max-sm:hidden">{t('views.title')}</span>
      </PopoverTrigger>
      <span className="sr-only" role="status" aria-live="polite">
        {note}
      </span>
      <PopoverContent
        side="top"
        align="start"
        scrim={false}
        className="w-72 gap-2 p-3"
      >
        <div className="text-sm font-medium">{t('views.list')}</div>
        {shownViews.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t(readOnly ? 'views.emptyReadOnly' : 'views.empty')}
          </p>
        ) : (
          <ul aria-label={t('views.list')} className="flex flex-col gap-1">
            {shownViews.map((v, i) => (
              <li key={v.id} className="flex items-center gap-1">
                {renaming === v.id ? (
                  <form className="flex flex-1 gap-1" onSubmit={commitRename}>
                    <Input
                      autoFocus
                      value={renameDraft}
                      maxLength={NAME_MAX}
                      aria-label={t('views.renameLabel', { name: v.name })}
                      onChange={(e) => setRenameDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Escape') {
                          e.stopPropagation()
                          setRenaming(null)
                        }
                      }}
                    />
                    <Button type="submit" size="sm">
                      {t('views.renameSave')}
                    </Button>
                  </form>
                ) : (
                  <>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="min-w-0 flex-1 justify-start"
                      aria-label={t('views.switchTo', { name: v.name })}
                      aria-keyshortcuts={
                        i < SWITCH_SLOTS ? `Alt+${String(i + 1)}` : undefined
                      }
                      onClick={() => {
                        apply(v)
                        setOpen(false)
                      }}
                    >
                      <span className="truncate">
                        <ClipReveal text={v.name} />
                        {v.name}
                      </span>
                      {i < SWITCH_SLOTS ? (
                        <kbd
                          aria-hidden="true"
                          className="ml-auto text-xs text-muted-foreground"
                        >
                          {`Alt+${String(i + 1)}`}
                        </kbd>
                      ) : null}
                    </Button>
                    {!readOnly ? (
                      <>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-sm"
                          aria-label={t('views.rename', { name: v.name })}
                          onClick={() => {
                            setRenaming(v.id)
                            setRenameDraft(v.name)
                          }}
                        >
                          <PencilGlassIcon
                            className="size-4"
                            aria-hidden="true"
                          />
                        </Button>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-sm"
                          aria-label={t('views.delete', { name: v.name })}
                          onClick={() => removeLater(v.id)}
                        >
                          <TrashGlassIcon
                            className="size-4"
                            aria-hidden="true"
                          />
                        </Button>
                      </>
                    ) : null}
                  </>
                )}
              </li>
            ))}
          </ul>
        )}
        {!readOnly ? (
          <form
            onSubmit={save}
            className="flex gap-1 border-t border-border pt-2"
          >
            <Input
              value={draft ?? placeholder}
              maxLength={NAME_MAX}
              aria-label={t('views.nameLabel')}
              onChange={(e) => setDraft(e.target.value)}
            />
            <Button
              type="submit"
              size="sm"
              disabled={
                (draft ?? placeholder).trim() === '' || muts.create.isPending
              }
            >
              {t('views.save')}
            </Button>
          </form>
        ) : null}
      </PopoverContent>
    </Popover>
  )
}

// ref: 6fe73002b357
