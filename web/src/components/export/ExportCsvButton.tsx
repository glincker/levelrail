import { DownloadGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { downloadCsv } from '@/lib/csvExport'

/** Saves the rows the page is showing. Rows are built on click, header first. */
export function ExportCsvButton({
  filename,
  rows,
  disabled,
}: Readonly<{
  filename: string
  rows: () => string[][]
  disabled?: boolean
}>) {
  const { t } = useTranslation('common')
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={disabled}
      onClick={() => {
        downloadCsv(filename, rows())
      }}
    >
      <DownloadGlassIcon size="1.4em" aria-hidden="true" />
      {t('copyView.csv')}
    </Button>
  )
}

// ref: 80bc218c6de5
