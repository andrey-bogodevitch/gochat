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
      <label className="file-label">
        Прикрепить файлы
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
