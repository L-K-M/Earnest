import {useState} from 'react'
import type {Entry} from './reader'
import {originalURL} from './reader'

type Attachment = {url: string; type: string; length: number}
type AttachmentKind = 'audio' | 'video' | 'file'

const audioExtensions = new Set(['aac', 'aif', 'aiff', 'flac', 'm4a', 'mp3', 'oga', 'ogg', 'opus', 'wav'])
const videoExtensions = new Set(['m4v', 'mov', 'mp4', 'mpeg', 'mpg', 'ogv', 'webm'])
const imageExtensions = new Set(['avif', 'bmp', 'gif', 'heic', 'heif', 'ico', 'jfif', 'jpeg', 'jpg', 'png', 'svg', 'tif', 'tiff', 'webp'])

function mimeType(type: string) {
  return type.split(';', 1)[0].trim().toLowerCase()
}

function attachmentExtension(rawURL: string) {
  try {
    return new URL(rawURL).pathname.split('.').pop()?.toLowerCase() ?? ''
  } catch {
    return ''
  }
}

function pictureAttachment(type: string, rawURL: string) {
  const mime = mimeType(type)
  return mime.startsWith('image/') || (mime === '' && imageExtensions.has(attachmentExtension(rawURL)))
}

function attachmentFileName(rawURL: string) {
  try {
    const parts = new URL(rawURL).pathname.split('/')
    const segment = parts[parts.length - 1]
    if (!segment) return ''
    let name = segment
    try { name = decodeURIComponent(segment) } catch { /* Show the valid address's undecoded segment. */ }
    return name.length <= 60 ? name : `${name.slice(0, 39)}…${name.slice(-20)}`
  } catch {
    return ''
  }
}

function attachmentKind(type: string, rawURL: string): AttachmentKind {
  const mime = mimeType(type)
  if (mime.startsWith('audio/')) return 'audio'
  if (mime.startsWith('video/')) return 'video'
  const extension = attachmentExtension(rawURL)
  if (audioExtensions.has(extension)) return 'audio'
  if (videoExtensions.has(extension)) return 'video'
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

// Assign the source only after a deliberate click. Browsers can ignore preload.
function Player({kind, url, label}: {kind: 'audio' | 'video'; url: string; label: string}) {
  const [active, setActive] = useState(false)
  if (!active) return <button type="button" aria-label={`Play ${label}`} onClick={() => setActive(true)}>Play</button>
  const Media = kind
  return <Media controls autoPlay playsInline preload="none" src={url} aria-label={`Play ${label}`} />
}

export function Enclosures({entry}: {entry: Entry}) {
  const attachments = (entry.enclosures ?? []).map(item => {
    const url = originalURL({url: item.url ?? ''})
    return url ? {url, type: item.type ?? '', length: item.length ?? 0} : null
  }).filter((item): item is Attachment => item !== null && !pictureAttachment(item.type, item.url))
  if (attachments.length === 0) return null
  return <section className="article-enclosures" aria-label="Attachments">
    <p className="muted">Playing or opening an attachment connects directly to the publisher.</p>
    {attachments.map((item, index) => {
      const kind = attachmentKind(item.type, item.url)
      const label = attachmentFileName(item.url) || (kind === 'audio' ? 'audio attachment' : kind === 'video' ? 'video attachment' : 'attachment')
      const size = attachmentSize(item.length)
      return <figure key={`${item.url}-${index}`}>
        {kind !== 'file' && <Player kind={kind} url={item.url} label={label} />}
        <figcaption><a href={item.url} target="_blank" rel="noopener noreferrer">Open {label}</a>{size && <> · {size}</>}</figcaption>
      </figure>
    })}
  </section>
}
