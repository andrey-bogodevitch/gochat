import { useRef, useState } from 'react'

export const MAX_FILES = 5
export const MAX_FILE_SIZE = 10 * 1024 * 1024

export function AttachmentPicker({ files, onChange, disabled }: {
  files: File[]
  onChange: (files: File[]) => void
  disabled?: boolean
}) {
  const inputRef = useRef<HTMLInputElement>(null)
  const [error, setError] = useState('')

  function addFiles(list: FileList | null) {
    if (!list) return
    const next = [...files]
    for (const file of Array.from(list)) {
      if (file.size > MAX_FILE_SIZE) {
        setError(`Файл ${file.name} больше 10 МБ`)
        continue
      }
      if (next.length >= MAX_FILES) {
        setError('Не более 5 файлов в одном сообщении')
        break
      }
      next.push(file)
    }
    onChange(next)
    if (inputRef.current) inputRef.current.value = ''
  }

  return (
    <div className="attachment-picker">
      <label className="file-label" title="Прикрепить файлы">
        <span className="sr-only">Прикрепить файлы</span>
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="m21.44 11.05-9.19 9.19a6 6 0 0 1-8.49-8.49l9.19-9.19a4 4 0 0 1 5.66 5.66l-9.2 9.19a2 2 0 0 1-2.83-2.83l8.49-8.48" />
        </svg>
        <input
          ref={inputRef}
          type="file"
          multiple
          disabled={disabled}
          onChange={(e) => addFiles(e.target.files)}
        />
      </label>
      {error && <p className="error" role="alert">{error}</p>}
      {files.length > 0 && (
        <ul className="pending-files">
          {files.map((file, index) => (
            <li key={`${file.name}-${index}`}>
              {file.name}
              <button
                type="button"
                aria-label={`Убрать файл ${file.name}`}
                onClick={() => {
                  setError('')
                  onChange(files.filter((_, i) => i !== index))
                }}
              >×</button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
