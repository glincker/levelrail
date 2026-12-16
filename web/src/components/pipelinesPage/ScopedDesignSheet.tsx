import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { SaveGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { useDebouncedValue } from '../../hooks/useDebouncedValue'
import type { PipelineOwner } from '../../lib/pipelineScope'
import {
  useScopedPipeline,
  useUpdateScopedPipeline,
} from '../../queries/scopedPipelines'
import PipelineDesigner from '../pipelineDesigner/PipelineDesigner'
import { useNotificationChannelsOptional } from '../../queries/notificationChannels'

export default function ScopedDesignSheet({
  owner,
  name,
  onClose,
}: {
  owner: PipelineOwner
  name: string
  onClose: () => void
}) {
  const { t } = useTranslation('pipelines')
  const { data, error } = useScopedPipeline(owner, name)
  const save = useUpdateScopedPipeline()
  const channels = useNotificationChannelsOptional().data ?? []
  // Names read better in YAML; a repeated name needs the id.
  const notifyChannels = channels.map((c) => ({
    value: channels.some((o) => o.id !== c.id && o.name === c.name)
      ? c.id
      : c.name,
    label: c.name,
  }))
  const [draft, setDraft] = useState<string | null>(null)
  const boxRef = useRef<HTMLTextAreaElement>(null)
  const saved = data?.yaml ?? ''
  const text = draft ?? saved
  const debounced = useDebouncedValue(text, 400)

  return (
    <Sheet open onOpenChange={(open) => (open ? undefined : onClose())}>
      <SheetContent side="right" className="sm:max-w-5xl">
        <SheetHeader>
          <SheetTitle>{name}</SheetTitle>
        </SheetHeader>
        <SheetBody className="px-4 pb-4">
          {error ? (
            <Alert variant="destructive">
              <AlertDescription>{error.message}</AlertDescription>
            </Alert>
          ) : !data ? (
            <Skeleton className="h-64 w-full" />
          ) : (
            // Design first: the graph needs the full width at every size.
            <div className="flex flex-col gap-3">
              <PipelineDesigner
                notifyChannels={notifyChannels}
                yaml={debounced || text}
                source={text}
                onChange={setDraft}
                onShowYaml={() => boxRef.current?.focus()}
              />
              <textarea
                ref={boxRef}
                value={text}
                onChange={(e) => setDraft(e.target.value)}
                spellCheck={false}
                wrap="off"
                aria-label={t('definitionGraph.yaml')}
                className="h-72 w-full resize-y overflow-auto rounded-lg border border-input bg-muted/20 p-3 font-mono text-xs leading-5 text-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
              />
              {save.error ? (
                <p role="alert" className="text-sm text-destructive">
                  {save.error.message}
                </p>
              ) : null}
              <Button
                className="self-start"
                disabled={text === saved || save.isPending}
                onClick={() =>
                  save.mutate(
                    { owner, name, yaml: text },
                    {
                      onSuccess: () =>
                        toast.add({
                          title: t('designer.saved'),
                          type: 'success',
                        }),
                    },
                  )
                }
              >
                <SaveGlassIcon size="1.4em" aria-hidden="true" />
                {t('designer.save')}
              </Button>
            </div>
          )}
        </SheetBody>
      </SheetContent>
    </Sheet>
  )
}

// ref: ccd74d9504e7
