// @vitest-environment jsdom
import {afterEach, describe, expect, it, vi} from 'vitest'
import {cleanup, fireEvent, render, screen, waitFor} from '@testing-library/react'
import {QueryClient, QueryClientProvider} from '@tanstack/react-query'
import {River} from './River'
import type {Entry, ReaderActions, View} from './reader'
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

const article = (id: number, overrides: Partial<Entry> = {}) => ({
  id, seq: id, title: `Article ${id}`, subscription_id: 1, deleted: false,
  state: {principal: 1, entry_id: id, state_rev: 0, seen: {value: 'unseen', rev: 0}, shelf: {value: 'none', rev: 0}, kept: {value: false, rev: 0}},
  ...overrides,
}) as Entry

const today: View = {kind: 'today', title: 'Today'}
const kept: View = {kind: 'kept', title: 'Kept'}

function mount(view: View, keptRows: Entry[] | Error) {
  const rows = [article(1), article(2)]
  const client = new QueryClient({defaultOptions: {queries: {retry: false}}})
  vi.mocked(request).mockImplementation(async path => {
    if (path.startsWith('/v1/positions')) return {seq: 0}
    if (path.includes('view=kept')) {
      if (keptRows instanceof Error) throw keptRows
      return {entries: keptRows}
    }
    return {entries: rows}
  })
  const actions: ReaderActions = {act: vi.fn().mockResolvedValue(undefined), state: entry => entry.state, deleted: entry => entry.deleted}
  const onOpen = vi.fn()
  render(<QueryClientProvider client={client}><River view={view} subscriptions={[]} actions={actions} selected={null} onSelect={vi.fn()} onOpen={onOpen} reading={false} shortcuts counts={false} summary={{seen: 0, done: 0, later: 0, kept: 0}} /></QueryClientProvider>)
  return {onOpen, actions}
}

describe('one from your Kept shelf', () => {
  it('offers a reread at the end of a list and opens a random kept article', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0)
    const {onOpen} = mount(today, [article(11), article(12)])
    await screen.findByText('That is everything in this view.')
    fireEvent.click(screen.getByRole('button', {name: 'One from your Kept shelf'}))
    await waitFor(() => expect(onOpen).toHaveBeenCalledTimes(1))
    expect(onOpen.mock.calls[0][0].id).toBe(11)
    const keptFetch = vi.mocked(request).mock.calls.find(([path]) => String(path).includes('view=kept'))
    expect(String(keptFetch?.[0])).toContain('limit=100')
  })

  it('picks among the non-deleted kept articles only', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0.99)
    const {onOpen} = mount(today, [article(11, {deleted: true}), article(12)])
    await screen.findByText('That is everything in this view.')
    fireEvent.click(screen.getByRole('button', {name: 'One from your Kept shelf'}))
    await waitFor(() => expect(onOpen).toHaveBeenCalledTimes(1))
    expect(onOpen.mock.calls[0][0].id).toBe(12)
  })

  it('does not offer the shelf on the Kept view itself', async () => {
    mount(kept, [article(11)])
    await screen.findByText('That is everything in this view.')
    expect(screen.queryByRole('button', {name: 'One from your Kept shelf'})).toBeNull()
  })

  it('says so honestly when nothing is kept', async () => {
    const {onOpen} = mount(today, [])
    await screen.findByText('That is everything in this view.')
    fireEvent.click(screen.getByRole('button', {name: 'One from your Kept shelf'}))
    await screen.findByText('Nothing kept yet. Press f on an article to keep it for good.')
    expect(onOpen).not.toHaveBeenCalled()
  })

  it('reports a failed shelf fetch instead of opening anything', async () => {
    const {onOpen} = mount(today, new Error('The server is resting.'))
    await screen.findByText('That is everything in this view.')
    fireEvent.click(screen.getByRole('button', {name: 'One from your Kept shelf'}))
    await screen.findByText('The server is resting.')
    expect(onOpen).not.toHaveBeenCalled()
  })
})
