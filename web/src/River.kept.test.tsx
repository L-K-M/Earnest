// @vitest-environment jsdom
import {afterEach, describe, expect, it, vi} from 'vitest'
import {cleanup, fireEvent, render, screen} from '@testing-library/react'
import {QueryClient, QueryClientProvider} from '@tanstack/react-query'
import {River} from './River'
import type {Entry, ReaderActions, View} from './reader'
import type {KeptCandidate} from './keptPick'
import {request} from './request'

vi.mock('./request', () => ({request: vi.fn()}))
vi.mock('./agents/Surfaces', () => ({TodayAgents: () => null, SessionChanges: () => null}))
vi.mock('./pipeline/Pipeline', () => ({Edition: () => null}))
vi.mock('./search/pipeline', () => ({usePipeline: () => ({status: {blurb: 'disabled'}})}))
vi.mock('@tanstack/react-virtual', () => ({useVirtualizer: ({count}: {count: number}) => ({
  getTotalSize: () => count * 100,
  getVirtualItems: () => Array.from({length: count}, (_, index) => ({index, size: 100, start: index * 100})),
  scrollToIndex: vi.fn(), options: {scrollMargin: 0}, measureElement: vi.fn(),
})}))

afterEach(() => {cleanup(); vi.clearAllMocks(); vi.restoreAllMocks()})

const article = (id: number) => ({
  id, seq: id, title: `Article ${id}`, subscription_id: 1, deleted: false,
  state: {principal: 1, entry_id: id, state_rev: 0, seen: {value: 'unseen', rev: 0}, shelf: {value: 'none', rev: 0}, kept: {value: false, rev: 0}},
}) as Entry

const today: View = {kind: 'today', title: 'Today'}
const kept: View = {kind: 'kept', title: 'Kept'}
const candidate: KeptCandidate = {id: 11, keptAt: 1770000000000, openedSince: false}

function mount(view: View, candidates: KeptCandidate[] | undefined) {
  const rows = [article(1), article(2)]
  const client = new QueryClient({defaultOptions: {queries: {retry: false}}})
  vi.mocked(request).mockImplementation(async path => path.startsWith('/v1/positions') ? {seq: 0} : {entries: rows})
  const actions: ReaderActions = {
    act: vi.fn().mockResolvedValue(undefined),
    state: entry => entry.state,
    deleted: entry => entry.deleted,
    keptCandidates: candidates === undefined ? undefined : () => candidates,
  }
  const onOpen = vi.fn()
  const onKeptPick = vi.fn()
  render(<QueryClientProvider client={client}><River view={view} subscriptions={[]} actions={actions} selected={null} onSelect={vi.fn()} onOpen={onOpen} onKeptPick={onKeptPick} reading={false} shortcuts counts={false} summary={{seen: 0, done: 0, later: 0, kept: 0}} /></QueryClientProvider>)
  return {onOpen, onKeptPick}
}

describe('one from your Kept shelf', () => {
  it('offers the pick at the end of a list only when something is kept', async () => {
    const {onKeptPick} = mount(today, [candidate])
    await screen.findByText('That is everything in this view.')
    const button = screen.getByRole('button', {name: 'One from your Kept shelf'})
    fireEvent.click(button)
    expect(onKeptPick).toHaveBeenCalledTimes(1)
  })

  it('shows no button when the local copy holds nothing kept', async () => {
    mount(today, [])
    await screen.findByText('That is everything in this view.')
    expect(screen.queryByRole('button', {name: 'One from your Kept shelf'})).toBeNull()
  })

  it('shows no button when the surface has no sync copy', async () => {
    mount(today, undefined)
    await screen.findByText('That is everything in this view.')
    expect(screen.queryByRole('button', {name: 'One from your Kept shelf'})).toBeNull()
  })

  it('shows no button on the Kept view itself', async () => {
    mount(kept, [candidate])
    await screen.findByText('That is everything in this view.')
    expect(screen.queryByRole('button', {name: 'One from your Kept shelf'})).toBeNull()
  })

  it('makes no network request for the pick', async () => {
    const {onKeptPick} = mount(today, [candidate])
    await screen.findByText('That is everything in this view.')
    fireEvent.click(screen.getByRole('button', {name: 'One from your Kept shelf'}))
    expect(onKeptPick).toHaveBeenCalledTimes(1)
    const entryFetches = vi.mocked(request).mock.calls.filter(([path]) => String(path).includes('view=kept'))
    expect(entryFetches).toHaveLength(0)
  })
})
