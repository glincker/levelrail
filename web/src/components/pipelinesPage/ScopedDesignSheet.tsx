import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import type { PipelineOwner } from '../../lib/pipelineScope'
import { useScopedPipeline } from '../../queries/scopedPipelines'
import PipelineDesigner from '../pipelineDesigner/PipelineDesigner'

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

  return (
    <Sheet open onOpenChange={(open) => (open ? undefined : onClose())}>
      <SheetContent side="right" className="sm:max-w-5xl">
        <SheetHeader>
          <SheetTitle>{name}</SheetTitle>
        </SheetHeader>
        <SheetBody>
          {error ? (
            <Alert variant="destructive">
              <AlertDescription>{error.message}</AlertDescription>
            </Alert>
          ) : !data ? (
            <Skeleton className="h-64 w-full" />
          ) : (
            <div className="grid items-start gap-3 lg:grid-cols-2">
              <pre
                tabIndex={0}
                aria-label={t('definitionGraph.yaml')}
                className="max-h-[28rem] overflow-auto rounded-lg border border-border bg-muted/20 p-3 font-mono text-xs text-foreground"
              >
                {data.yaml}
              </pre>
              <PipelineDesigner yaml={data.yaml ?? ''} />
            </div>
          )}
        </SheetBody>
      </SheetContent>
    </Sheet>
  )
}

// ref: ccd74d9504e7
