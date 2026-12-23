import {useMemo, useSyncExternalStore} from 'react'
import type {SidebarItem} from './folderMoves'

const CHANGED = 'earnest-sidebar-pins'

function subscribe(refresh: () => void) {
  window.addEventListener('storage', refresh)
  window.addEventListener(CHANGED, refresh)
  return () => {
    window.removeEventListener('storage', refresh)
    window.removeEventListener(CHANGED, refresh)
  }
}

function read(raw: string | null): SidebarItem[] {
  if (!raw) return []
  try {
    const stored = JSON.parse(raw)
    if (!Array.isArray(stored)) return []
    const unique = new Map<string, SidebarItem>()
    for (const item of stored) {
      if ((item?.kind === 'folder' || item?.kind === 'feed') && Number.isSafeInteger(item.id) && item.id > 0) {
        unique.set(pinKey(item), {kind: item.kind, id: item.id})
      }
    }
    return [...unique.values()]
  } catch {
    return []
  }
}

export const pinKey = (item: SidebarItem) => `${item.kind}:${item.id}`

// The browser owns the order. Both sidebar layouts and any other open tabs
// read the same shortcuts, scoped to the account on this origin.
export function useSidebarPins(identity: {user_id: number; principal_id: number} | null, generation: string | undefined) {
  // A restored database can reuse IDs. Wait for the local sync cursor so
  // a shortcut can never refer to a different source after a restore.
  const key = identity && generation ? `earnest.sidebar.pins.${identity.user_id}.${identity.principal_id}.${generation}` : null
  const raw = useSyncExternalStore(subscribe, () => {
    try { return key && localStorage.getItem(key) } catch { return null }
  })
  const pins = useMemo(() => read(raw), [raw])
  if (!key) return {pins, setPinned: undefined}
  const setPinned = (item: SidebarItem, pinned: boolean) => {
    try {
      // Another tab may have changed the list while this menu was open.
      const current = read(localStorage.getItem(key))
      const index = current.findIndex(pin => pinKey(pin) === pinKey(item))
      if (pinned === (index >= 0)) return
      if (pinned) current.push(item)
      else current.splice(index, 1)
      localStorage.setItem(key, JSON.stringify(current))
    } catch (cause) {
      throw new Error('Could not save sidebar pins. Allow site storage and try again.', {cause})
    }
    window.dispatchEvent(new Event(CHANGED))
  }
  return {pins, setPinned}
}
