import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { useGpuNodes } from '../../queries/models'
import { useServiceTemplate } from '../../queries/serviceTemplates'

/** Warns above Deploy when a template wants a GPU or host devices and the picked server has no GPU. */
export function TemplateHardwareNotice({
  templateId,
  node,
  onNode,
}: Readonly<{
  templateId: string
  /** Picked node id, empty for this server. */
  node: string
  onNode: (node: string) => void
}>) {
  const { t } = useTranslation('liftInstall')
  const detail = useServiceTemplate(templateId).data
  const nodes = useGpuNodes().data
  const wants =
    detail?.requires_gpu === true ||
    detail?.requirements.findings.some(
      (f) => f.code === 'gpu' || f.code === 'devices',
    )
  if (!wants || !nodes) return null
  const has = (n: (typeof nodes)[number]) => n.present && n.gpu_count > 0
  const target = nodes.find((n) =>
    node === '' ? n.is_local : n.node_id === node,
  )
  if (target && has(target)) return null
  const others = nodes.filter((n) => has(n) && n.schedulable)
  return (
    <Alert>
      <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
      <AlertDescription className="space-y-2">
        <p>{others.length > 0 ? t('noGpu') : t('noGpuAnywhere')}</p>
        <span className="flex flex-wrap gap-2">
          {others.map((n) => (
            <Button
              key={n.node_id}
              type="button"
              size="sm"
              onClick={() => {
                onNode(n.is_local ? '' : n.node_id)
              }}
            >
              {t('useNode', { name: n.name })}
            </Button>
          ))}
          <Button
            type="button"
            size="sm"
            variant="outline"
            render={<Link to="/nodes" />}
            nativeButton={false}
          >
            {t('openNodes')}
          </Button>
        </span>
      </AlertDescription>
    </Alert>
  )
}

// ref: f8592e85a777
