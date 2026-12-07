import { useContext } from 'react'
import { useTranslation } from 'react-i18next'
import {
  DownloadGlassIcon,
  LinkGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { ActionMenu, type ActionMenuItem } from '@/components/kit'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useCopyToClipboard } from '../hooks/useCopyToClipboard'
import { BrandContext } from '../lib/brandContext'
import { downloadCsv, tableToRows } from '../lib/csvExport'
import { clientName } from '../lib/cliCommand'
import { buildListCommand, type ListResource } from '../lib/listViewCommand'

/** CopyListView copies the current list view as a link or as the matching CLI command. */
export function CopyListView({
  resource,
  environment,
  partial,
}: {
  resource: ListResource
  environment?: string
  // True when active filters have no CLI flag, so the command is broader than the view.
  partial: boolean
}) {
  const { t } = useTranslation('common')
  const brand = useContext(BrandContext)
  const { copy } = useCopyToClipboard()
  if (!brand) return null

  const done = (value: string, title: string) => {
    copy(value)
    toast.add({
      title,
      description: partial ? t('copyView.partial') : undefined,
      type: 'success',
    })
  }
  const items: ActionMenuItem[] = [
    {
      id: 'link',
      label: t('copyView.link'),
      icon: <LinkGlassIcon size="1.4em" aria-hidden="true" />,
      onSelect: () => {
        done(window.location.href, t('copyView.copiedLink'))
      },
    },
    {
      id: 'cli',
      label: t('copyView.cli'),
      icon: <TerminalGlassIcon size="1.4em" aria-hidden="true" />,
      onSelect: () => {
        done(
          buildListCommand({
            cli: clientName(brand),
            resource,
            environment,
          }),
          t('copyView.copiedCli'),
        )
      },
    },
    {
      id: 'csv',
      label: t('copyView.csv'),
      icon: <DownloadGlassIcon size="1.4em" aria-hidden="true" />,
      onSelect: () => {
        // The rendered table holds exactly the filtered rows and visible headers.
        const table =
          document.querySelector<HTMLTableElement>('main table, table')
        if (!table) {
          toast.add({ title: t('copyView.csvNone'), type: 'info' })
          return
        }
        downloadCsv(`${resource}.csv`, tableToRows(table))
      },
    },
  ]
  return (
    <ActionMenu
      trigger={
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('copyView.trigger')}
          title={t('copyView.trigger')}
        >
          <LinkGlassIcon size="1.4em" aria-hidden="true" />
        </Button>
      }
      items={items}
    />
  )
}

// ref: 699a500ea2d1
