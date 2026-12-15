import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'

function safeUrl(url: string): string {
  const trimmed = url.trim()
  if (/^(https?:|mailto:)/i.test(trimmed) || trimmed.startsWith('/api/attachments/')) return trimmed
  return ''
}

export function Markdown({ children }: { children: string }) {
  return (
    <div className="markdown">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        skipHtml
        urlTransform={safeUrl}
        components={{
          a: ({ href, children: linkChildren }) => {
            const safe = href && safeUrl(href) ? href : ''
            if (!safe) return <span>{linkChildren}</span>
            return <a href={safe} target="_blank" rel="noopener noreferrer">{linkChildren}</a>
          },
        }}
      >
        {children}
      </ReactMarkdown>
    </div>
  )
}
