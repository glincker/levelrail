import { useState, type DragEvent } from 'react'
import { importTemplateMaxBytes } from '../lib/importTemplate'

const carriesFiles = (e: DragEvent) =>
  Array.from(e.dataTransfer.types).includes('Files')

export function useEnvFileDrop(onFile: (file: File) => void) {
  const [over, setOver] = useState(false)
  return {
    over,
    handlers: {
      onDragOver: (e: DragEvent) => {
        if (!carriesFiles(e)) return
        e.preventDefault()
        setOver(true)
      },
      onDragLeave: (e: DragEvent) => {
        if (e.currentTarget.contains(e.relatedTarget as Node | null)) return
        setOver(false)
      },
      onDrop: (e: DragEvent) => {
        if (!carriesFiles(e)) return
        e.preventDefault()
        setOver(false)
        const file = e.dataTransfer.files[0]
        if (file) onFile(file)
      },
    },
  }
}

export function envFileTooLarge(file: File): boolean {
  return file.size > importTemplateMaxBytes()
}

// ref: ed2a3865d43b
