import { useTranslation } from 'react-i18next'
import { CopyGlassIcon, DownloadGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { toast } from '@/components/ui/toast'
import { saveBlobAs } from '../../lib/visitorsExport'
import {
  fetchTopologyText,
  type TopologyTextFormat,
} from '../../queries/topologyExport'

const FORMATS: { id: TopologyTextFormat; label: string; ext: string }[] = [
  { id: 'mermaid', label: 'Mermaid', ext: 'mmd' },
  { id: 'dot', label: 'DOT', ext: 'dot' },
]

export default function TopologyExportMenu({
  projectId,
}: {
  projectId: string
}) {
  const { t } = useTranslation('infraCanvas')

  const run = async (
    action: 'copy' | 'download',
    format: (typeof FORMATS)[number],
    scope?: string,
  ) => {
    try {
      const text = await fetchTopologyText(format.id, scope)
      if (action === 'copy') {
        await navigator.clipboard.writeText(text)
        toast.add({ title: t('export.copied'), type: 'success' })
      } else {
        saveBlobAs(
          new Blob([text], { type: 'text/plain' }),
          `topology-${scope ?? 'all'}.${format.ext}`,
        )
      }
    } catch (err) {
      toast.add({
        title: t('export.failed'),
        description: err instanceof Error ? err.message : String(err),
        type: 'error',
      })
    }
  }

  const items = (scope?: string) =>
    FORMATS.flatMap((f) =>
      (['copy', 'download'] as const).map((action) => {
        const Icon = action === 'copy' ? CopyGlassIcon : DownloadGlassIcon
        return (
          <DropdownMenuItem
            key={`${scope ?? 'all'}:${f.id}:${action}`}
            onClick={() => void run(action, f, scope)}
          >
            <Icon aria-hidden="true" />
            {t(`export.${action}${scope ? '' : 'All'}`, { format: f.label })}
          </DropdownMenuItem>
        )
      }),
    )

  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button variant="ghost" size="sm" />}>
        <DownloadGlassIcon className="size-5" aria-hidden="true" />
        {t('export.trigger')}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" side="top">
        {items(projectId)}
        <DropdownMenuSeparator />
        {items()}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// ref: 2588bfd70735
