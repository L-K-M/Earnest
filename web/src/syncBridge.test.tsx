// @vitest-environment jsdom
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {cleanup, fireEvent, render, screen, waitFor} from '@testing-library/react'
import {useState} from 'react'
import type {Entry} from './reader'
import {StorageError} from './sync/store'

const fake = vi.hoisted(() => ({startError: null as Error | null, queueError: null as Error | null}))

vi.mock('./sync/runtime', () => ({
  ReaderSync: class {
    async start() { if (fake.startError) throw fake.startError }
    subscribe(listener: (value: unknown) => void) {
      listener({bootstrapped: true, cursor: {generation: 'g1', rev: 0n}, outboxSize: 0})
      return () => {}
    }
    async stop() {}
    status() { return {bootstrapped: true, cursor: {generation: 'g1', rev: 0n}, outboxSize: 0, inflight: false, syncing: false, leader: true, lastError: null} }
    cursor() { return {generation: 'g1', rev: 0n} }
    async observe() {}
    async queue() { if (fake.queueError) throw fake.queueError }
    async queueRange() { if (fake.queueError) throw fake.queueError }
    kick() {}
    hasEntry() { return false }
    state() { return {} }
    newestSeq() { return 0n }
    isDeleted() { return false }
  },
}))

import {useReaderSync} from './syncBridge'

const time = '2026-11-01T00:00:00Z'
const register = (value: string | boolean) => ({value, rev: 0, occurred_at: time, actor: 1, source: 'passive'})
const article = {
  id: 1, seq: 1, rev: 1, title: 'Article 1', subscription_id: 1, feed_id: 1, url: 'https://news.test/1', author: '', deleted: false,
  first_seen_at: time, published_at: time,
  state: {principal: 1, entry_id: 1, state_rev: 0, seen: register('unseen'), shelf: register('none'), kept: register(false)},
} as Entry

function Harness() {
  const sync = useReaderSync({user_id: 1, principal_id: 1}, () => {})
  const [failure, setFailure] = useState('')
  return <>
    <p role="status">{sync.error || sync.status}</p>
    <button type="button" onClick={() => {
      void sync.act(article, 'seen', 'seen').catch(error => setFailure(error instanceof Error ? error.message : String(error)))
    }}>Mark read</button>
    {failure && <p role="alert">{failure}</p>}
  </>
}

beforeEach(() => {
  fake.startError = null
  fake.queueError = null
  vi.stubGlobal('indexedDB', {})
  Object.defineProperty(navigator, 'locks', {configurable: true, value: {request: vi.fn()}})
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('sync storage failures', () => {
  it('shows the reader plain words when sync cannot open storage', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined)
    fake.startError = new StorageError('indexedDB open failed', 'Browser storage could not be opened.')
    render(<Harness />)
    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('Browser storage could not be opened.'))
    expect(screen.getByRole('status').textContent).not.toContain('indexedDB')
    expect(warn).toHaveBeenCalledWith('Reading sync storage error:', fake.startError)
  })

  it('shows the reader plain words when a reading action cannot be saved', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined)
    fake.queueError = new StorageError('IndexedDB transaction failed', 'Browser storage could not save the change.')
    render(<Harness />)
    await screen.findByText('Reading actions synced.')
    fireEvent.click(screen.getByRole('button', {name: 'Mark read'}))
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('Browser storage could not save the change.'))
    expect(screen.getByRole('alert').textContent).not.toContain('IndexedDB')
    expect(warn).toHaveBeenCalledWith('Reading sync storage error:', fake.queueError)
  })
})
