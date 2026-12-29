import type {Entry} from './reader'
import {originalURL} from './reader'

type Attachment = {url: string; type: string; length: number}
type AttachmentKind = 'audio' | 'video' | 'file'

const audioExtensions = new Set(['aac', 'aif', 'aiff', 'flac', 'm4a', 'mp3', 'oga', 'ogg', 'opus', 'wav'])
const videoExtensions = new Set(['m4v', 'mov', 'mp4', 'mpeg', 'mpg', 'ogv', 'webm'])

function attachmentKind(type: string, rawURL: string): AttachmentKind {
  const mime = type.split(';', 1)[0].trim().toLowerCase()
  if (mime.startsWith('audio/')) return 'audio'
  if (mime.startsWith('video/')) return 'video'
  try {
    const extension = new URL(rawURL).pathname.split('.').pop()?.toLowerCase() ?? ''
    if (audioExtensions.has(extension)) return 'audio'
    if (videoExtensions.has(extension)) return 'video'
  } catch {
    // originalURL below decides whether the attachment can be shown.
  }
  return 'file'
}

function attachmentSize(length: number): string {
  if (length <= 0) return ''
  if (length < 1000) return `${length} ${length === 1 ? 'byte' : 'bytes'}`
  const units = ['KB', 'MB', 'GB', 'TB']
  let size = length / 1000
  let unit = 0
  while (size >= 1000 && unit < units.length - 1) {
    size /= 1000
    unit += 1
  }
  const rounded = size >= 10 ? Math.round(size) : Math.round(size * 10) / 10
  return `${rounded} ${units[unit]}`
}

// Publisher-declared media stays outside the sanitised article document.
// Preloading is off so merely opening the article does not contact the
// publisher; pressing play or opening the link is the reader's choice.
export function Enclosures({entry}: {entry: Entry}) {
  const attachments = (entry.enclosures ?? []).map(item => {
    const url = originalURL({url: item.url ?? ''})
    return url ? {url, type: item.type ?? '', length: item.length ?? 0} : null
  }).filter((item): item is Attachment => item !== null)
  if (attachments.length === 0) return null
  return <section className="article-enclosures" aria-label="Attachments">
    {attachments.map((item, index) => {
      const kind = attachmentKind(item.type, item.url)
      const label = kind === 'audio' ? 'audio attachment' : kind === 'video' ? 'video attachment' : 'attachment'
      const size = attachmentSize(item.length)
      return <figure key={`${item.url}-${index}`}>
        {kind === 'audio' && <audio controls preload="none" src={item.url} aria-label={`Play ${label}`} />}
        {kind === 'video' && <video controls preload="none" playsInline src={item.url} aria-label={`Play ${label}`} />}
        <figcaption><a href={item.url} target="_blank" rel="noopener noreferrer">Open {label}</a>{size && <> · {size}</>}</figcaption>
      </figure>
    })}
  </section>
}
