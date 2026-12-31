import {useEffect, useRef, useState} from 'react'
import {requestText} from './request'
import {ReaderSync, type RequestFn} from './sync/runtime'
import {type Entry, type EntryState, type Register, type Value} from './reader'
import {parseJson} from './sync/json'
import {decodeEntry, decodeState} from './sync/wire'
import {formatTime} from './sync/time'
import type {Register as SyncRegister, State} from './sync/types'
import {keptCandidates as readKeptCandidates, type KeptCandidate} from './keptPick'
import {StorageError} from './sync/store'

// Browser-storage failures keep their technical message in the console; the
// reader gets the plain sentence the store supplies instead.
function readerFailure(error: unknown, fallback: string): string {
  if (error instanceof StorageError) {
    console.warn('Reading sync storage error:', error)
    return error.readerMessage
  }
  return error instanceof Error && error.message ? error.message : fallback
}

function readerError(error: unknown, fallback: string): Error {
  if (error instanceof StorageError) {
    console.warn('Reading sync storage error:', error)
    return new Error(error.readerMessage)
  }
  return error instanceof Error ? error : new Error(fallback)
}

function safeNumber(value: bigint): number {
  const number = Number(value)
  if (!Number.isSafeInteger(number)) throw new Error('This identifier exceeds the reader’s supported range.')
  return number
}
export function nativeState(state: State): EntryState {
  const register = (value: SyncRegister) => ({value: value.value === 'true' ? true : value.value === 'false' ? false : value.value, rev:safeNumber(value.rev), occurred_at:formatTime(value.occurredAt), actor:safeNumber(value.actor), source:value.source})
  return {principal:safeNumber(state.principal), entry_id:safeNumber(state.entryId), state_rev:safeNumber(state.stateRev), seen:register(state.seen), shelf:register(state.shelf), kept:register(state.kept)}
}
const syncRequest: RequestFn = async <T,>(path: string, options?: RequestInit): Promise<T> => await requestText(path, options) as T

export function useReaderSync(identity: {user_id: number; principal_id: number} | null, onChanges: (reason?: 'generation') => void) {
  const runtime = useRef<ReaderSync | null>(null)
  const [status, setStatus] = useState('Opening sync…')
  const [generation, setGeneration] = useState('')
  const [ready, setReady] = useState(false)
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const [, setRevision] = useState(0)
  const changes = useRef(onChanges)
  // A queued write leaves the register's revision as it was, so a delayed
  // passive write needs this to see a newer deliberate choice.
  const seenChoices = useRef(new Map<number, number>())
  useEffect(() => {changes.current=onChanges},[onChanges])
  const userID=identity?.user_id
  const principal=identity?.principal_id
  useEffect(() => {
    if (principal === undefined || userID === undefined) return
    let alive=true
    let cleanup: (()=>void)|undefined
    const start = async () => {
      // A shared outbox requires a cross-tab lock, including in HTTP tailnets.
      if (!navigator.locks) throw new Error('Shared reading actions need Web Locks. Open Earnest over HTTPS or localhost in a current browser.')
      if (!window.indexedDB) throw new Error('IndexedDB is unavailable. Allow browser storage to save reading actions.')
      const sync=new ReaderSync({request:syncRequest, principal:BigInt(principal), device:`user:${userID}:principal:${principal}`, onDropped:dropped => {
        if (alive) setError(dropped.length === 1 ? 'One reading action could not be saved and was dropped.' : `${dropped.length} reading actions could not be saved and were dropped.`)
      }, onError:error=>{if(alive)setError(readerFailure(error, 'Sync failed.'))}})
      runtime.current=sync
      let lastCursor=''
      let lastGeneration=''
      const unsubscribe=sync.subscribe(value=>{
        if (!alive) return
        setReady(value.bootstrapped)
        setGeneration(value.cursor.generation)
        setStatus(value.bootstrapped ? (value.outboxSize ? `${value.outboxSize} reading ${value.outboxSize === 1 ? 'action' : 'actions'} waiting to sync.` : 'Reading actions synced.') : 'Restoring reading state…')
        const cursor=`${value.cursor.generation}:${value.cursor.rev}`
        if (cursor !== lastCursor) {
          const rotated=lastGeneration !== '' && value.cursor.generation !== lastGeneration
          lastCursor=cursor;lastGeneration=value.cursor.generation
          changes.current(rotated ? 'generation' : undefined)
        }
        setRevision(old=>old+1)
      })
      cleanup=()=>{unsubscribe();void sync.stop()}
      await sync.start()
      return cleanup
    }
    void start().then(stop=>{if(!alive)stop?.()}).catch(error=>{cleanup?.();if(alive){runtime.current=null;setReady(false);setError(readerFailure(error, 'Could not start sync.'))}})
    return () => {alive=false;cleanup?.();runtime.current=null}
  },[principal,userID,attempt])
  return {
    ready,status,error,generation,
    deleted:(entry:Entry):boolean => entry.deleted || runtime.current?.isDeleted(BigInt(entry.id)) === true,
    state:(entry:Entry):EntryState => {
      const sync=runtime.current
      if (!sync || !sync.hasEntry(BigInt(entry.id))) return entry.state
      return nativeState(sync.state(BigInt(principal ?? entry.state.principal),BigInt(entry.id)))
    },
    seenChoices:(entry:Entry):number => seenChoices.current.get(entry.id) ?? 0,
    act:async (entry:Entry, register:Register, value:Value, kind:'explicit'|'passive'='explicit'):Promise<void> => {
      // Before the first await, so no timer can run between choice and count.
      if (register === 'seen' && kind === 'explicit') seenChoices.current.set(entry.id, (seenChoices.current.get(entry.id) ?? 0) + 1)
      const sync=runtime.current
      if (!sync) throw new Error('Reading actions are still being set up. Try again in a moment.')
      try {
        if (!sync.status().bootstrapped) throw new Error('Reading actions are still being restored. Try again in a moment.')
        const generation=sync.cursor().generation
        await sync.observe(decodeEntry(parseJson(JSON.stringify(entry))), decodeState(parseJson(JSON.stringify(entry.state))), generation)
        await sync.queue(BigInt(entry.id),register,value,kind)
        sync.kick()
      } catch (error) { throw readerError(error, 'Could not save the reading action.') }
    },
    actRange:async (scope:{kind:'all'|'subscriptions'|'folder'; ids:number[]}, throughSeq:number):Promise<void> => {
      const sync=runtime.current
      if (!sync) throw new Error('Reading actions are still being set up. Try again in a moment.')
      try {
        if (!sync.status().bootstrapped) throw new Error('Reading actions are still being restored. Try again in a moment.')
        await sync.queueRange({kind:scope.kind, ids:scope.ids.map(id => BigInt(id))}, {throughSeq:BigInt(throughSeq)})
        sync.kick()
      } catch (error) { throw readerError(error, 'Could not save the reading action.') }
    },
    // The newest article this device has synced, or 0 while sync is closed.
    newestSeq:():number => {
      const sync=runtime.current
      return sync ? safeNumber(sync.newestSeq()) : 0
    },
    // Kept articles as the local copy knows them, for the reread pick at the
    // end of a list. Reads no network: the copy is the bootstrap window, so
    // the pick works offline and covers what this device has actually synced.
    keptCandidates:():KeptCandidate[] => {
      const sync=runtime.current
      if (!sync || principal === undefined || !sync.status().bootstrapped) return []
      return readKeptCandidates(sync.entriesAll(), id => sync.state(BigInt(principal), id))
    },
    retry:() => {setError('');if(runtime.current)runtime.current.kick();else setAttempt(old=>old+1)},
  }
}
