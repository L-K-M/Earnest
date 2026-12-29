// @vitest-environment jsdom
import {afterEach,expect,it,vi} from 'vitest'
import {cleanup,fireEvent,render,screen,waitFor,within} from '@testing-library/react'
import {QueryClient,QueryClientProvider} from '@tanstack/react-query'
import {request} from '../request'
import type {Subscription} from '../reader'
import {MoreLikeThis,Search} from './Search'
vi.mock('../request',() => ({request:vi.fn()}))

afterEach(() => {cleanup();vi.resetAllMocks()})
const article = {kind:'entry',entry_id:4,title:'Funding news',snippet:'Publisher text'}
const note = {kind:'agent_note',entry_id:4,annotation_id:9,title:'Funding news',agent_name:'Morning Agent',snippet:'<img src=x onerror=alert(1)> https://evil.example'}
function mount(pipeline='enabled',saved=false) {
  vi.mocked(request).mockImplementation(async (path,options) => {
    if (path === '/v1/pipeline') return {embed:pipeline,classify:pipeline,semantic:pipeline,watch:pipeline}
    if (path.startsWith('/v1/search?')) return {matches:[article,note],next_cursor:'page-2'}
    if (path.startsWith('/v1/entries?')) return {entries:[{id:4,title:'Funding news'}]}
    if (path === '/v1/saved-searches' && options?.method === 'POST') return {id:12}
    if (path === '/v1/saved-searches') return []
    return {matches:[]}
  })
  const onOpen = vi.fn()
  render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}><Search saved={saved ? {id:3,name:'Funding view',query:'funding',filters:{folder_id:7,mode:'hybrid',limit:10}} : undefined} onOpen={onOpen}/></QueryClientProvider>)
  return {onOpen}
}
async function search() {
  fireEvent.change(screen.getByLabelText('Search your feeds'),{target:{value:'funding'}})
  fireEvent.click(screen.getByRole('button',{name:'Search'}))
  return screen.findByRole('region',{name:'Agent note matches'})
}
it('reports a pipeline lookup failure while leaving full-text search usable',async () => {
  vi.mocked(request).mockImplementation(async path => {
    if (path === '/v1/pipeline') throw new Error('Pipeline unavailable')
    return {matches:[article]}
  })
  render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}><Search onOpen={vi.fn()}/></QueryClientProvider>)
  expect(await screen.findByRole('alert')).toHaveProperty('textContent','Could not check whether AI search features are available.')
  fireEvent.change(screen.getByLabelText('Search your feeds'),{target:{value:'funding'}})
  fireEvent.click(screen.getByRole('button',{name:'Search'}))
  expect(await screen.findByRole('button',{name:'Funding news'})).toBeTruthy()
  expect(request).toHaveBeenCalledWith('/v1/search?q=funding&mode=fulltext',expect.anything())
})

it('separates inert agent notes and labels their author, opens publisher entries',async () => {
  const {onOpen} = mount('disabled')
  const notes = await search()
  expect(within(notes).getByText('Agent note · Morning Agent')).toBeTruthy()
  expect(within(notes).getByText(note.snippet)).toBeTruthy()
  expect(notes.querySelector('img, a')).toBeNull()
  const articles = screen.getByRole('region',{name:'Article matches'})
  fireEvent.click(within(articles).getByRole('button',{name:'Funding news'}))
  await waitFor(() => expect(onOpen).toHaveBeenCalledWith({id:4,title:'Funding news'}))
  expect(screen.queryByLabelText('Search mode')).toBeNull()
})
it('switches to hybrid mode, pages using opaque cursors, and saves its exact query as a sidebar view',async () => {
  mount()
  await screen.findByLabelText('Search mode')
  await search()
  fireEvent.change(screen.getByLabelText('Search mode'),{target:{value:'hybrid'}})
  await waitFor(() => expect(request).toHaveBeenCalledWith('/v1/search?q=funding&mode=hybrid',expect.anything()))
  fireEvent.click(await screen.findByRole('button',{name:'More search results'}))
  await waitFor(() => expect(request).toHaveBeenCalledWith('/v1/search?q=funding&mode=hybrid&cursor=page-2',expect.anything()))
  fireEvent.change(screen.getByLabelText('Saved search name'),{target:{value:'Funding'}})
  fireEvent.click(screen.getByRole('button',{name:'Save search as a view'}))
  await waitFor(() => expect(request).toHaveBeenCalledWith('/v1/saved-searches',{method:'POST',body:JSON.stringify({name:'Funding',query:'funding',filters:{mode:'hybrid'}})}))
  expect(await screen.findByText('Search saved in the sidebar.')).toBeTruthy()
})
it('deletes a saved search from the search panel',async () => {
  mount('enabled',true)
  fireEvent.click(await screen.findByRole('button',{name:'Delete “Funding view”'}))
  const dialog = await screen.findByRole('dialog')
  expect(dialog.textContent).toMatch(/Delete the saved search/)
  fireEvent.click(within(dialog).getByRole('button',{name:'Delete'}))
  await waitFor(() => expect(request).toHaveBeenCalledWith('/v1/saved-searches/3',{method:'DELETE'}))
  expect(await screen.findByText('Saved search deleted. It is gone from the sidebar.')).toBeTruthy()
  expect(screen.queryByLabelText('Rename saved search')).toBeNull()
  expect(screen.getByRole('heading',{name:'Search'})).toBeTruthy()
  expect((screen.getByLabelText('Search your feeds') as HTMLInputElement).value).toBe('funding')
})
it('populates the rename field without renaming until submitted',async () => {
  mount('enabled',true)
  expect((await screen.findByLabelText('Rename saved search') as HTMLInputElement).value).toBe('Funding view')
  expect(vi.mocked(request).mock.calls.some(([path,options]) => path.startsWith('/v1/saved-searches/3') && options?.method === 'PATCH')).toBe(false)
})
it('renames the saved search explicitly and invalidates the sidebar cache',async () => {
  const client = new QueryClient({defaultOptions:{queries:{retry:false}}})
  client.setQueryData(['saved-searches'],[{id:3,name:'Funding view',query:'funding',filters:{folder_id:7,mode:'hybrid',limit:10}}])
  vi.mocked(request).mockImplementation(async (path,options) => {
    if (path === '/v1/pipeline') return {embed:'enabled',classify:'enabled',semantic:'enabled',watch:'enabled'}
    if (path.startsWith('/v1/search?')) return {matches:[],next_cursor:''}
    if (path === '/v1/saved-searches/3' && options?.method === 'PATCH') return {}
    if (path === '/v1/saved-searches') return []
    return {}
  })
  render(<QueryClientProvider client={client}><Search saved={{id:3,name:'Funding view',query:'funding',filters:{folder_id:7,mode:'hybrid',limit:10}}} onOpen={vi.fn()} folders={[{id:7,name:'Work',parent_id:0,rev:1,deleted:false}]}/></QueryClientProvider>)
  const field = await screen.findByLabelText('Rename saved search') as HTMLInputElement
  expect(field.value).toBe('Funding view')
  fireEvent.change(field,{target:{value:'  Renamed view  '}})
  fireEvent.click(screen.getByRole('button',{name:'Rename'}))
  await waitFor(() => expect(request).toHaveBeenCalledWith('/v1/saved-searches/3',{method:'PATCH',body:JSON.stringify({name:'Renamed view'})}))
  await waitFor(() => expect(client.getQueryState(['saved-searches'])?.isInvalidated).toBe(true))
  expect(await screen.findByText('Saved search renamed.')).toBeTruthy()
  expect(screen.getByRole('heading',{name:'Renamed view'})).toBeTruthy()
  expect(screen.getByRole('button',{name:'Delete “Renamed view”'})).toBeTruthy()
  fireEvent.change(field,{target:{value:'Unsaved name'}})
  expect(screen.queryByText('Saved search renamed.')).toBeNull()
  expect((screen.getByLabelText('Search your feeds') as HTMLInputElement).value).toBe('funding')
  expect((screen.getByLabelText('Folder') as HTMLSelectElement).value).toBe('7')
})
it('reports a failed rename without invalidating the sidebar',async () => {
  const client = new QueryClient({defaultOptions:{queries:{retry:false}}})
  client.setQueryData(['saved-searches'],[{id:3,name:'Funding view',query:'funding',filters:{mode:'fulltext'}}])
  vi.mocked(request).mockImplementation(async (path,options) => {
    if (path === '/v1/pipeline') return {embed:'enabled',classify:'enabled',semantic:'enabled',watch:'enabled'}
    if (path === '/v1/saved-searches/3' && options?.method === 'PATCH') throw new Error('Rename failed')
    if (path.startsWith('/v1/search?')) return {matches:[],next_cursor:''}
    return {}
  })
  render(<QueryClientProvider client={client}><Search saved={{id:3,name:'Funding view',query:'funding',filters:{mode:'fulltext'}}} onOpen={vi.fn()}/></QueryClientProvider>)
  fireEvent.change(await screen.findByLabelText('Rename saved search'),{target:{value:'Broken'}})
  fireEvent.click(screen.getByRole('button',{name:'Rename'}))
  expect(await screen.findByRole('alert')).toHaveProperty('textContent','Rename failed')
  expect(client.getQueryState(['saved-searches'])?.isInvalidated).toBe(false)
  expect((screen.getByLabelText('Rename saved search') as HTMLInputElement).value).toBe('Broken')
})
it('rejects a blank rename without sending a request',async () => {
  mount('enabled',true)
  fireEvent.change(await screen.findByLabelText('Rename saved search'),{target:{value:'   '}})
  fireEvent.click(screen.getByRole('button',{name:'Rename'}))
  expect(await screen.findByText('Enter a name for the saved search.')).toBeTruthy()
  expect(vi.mocked(request).mock.calls.some(([path,options]) => path.startsWith('/v1/saved-searches/3') && options?.method === 'PATCH')).toBe(false)
})
it('preserves saved filters and offers full text when hybrid is paused',async () => {
  mount('enabled',true)
  await screen.findByLabelText('Search mode')
  vi.mocked(request).mockImplementation(async path => path === '/v1/pipeline' ? {embed:'enabled'} : {matches:[],status:'paused'})
  fireEvent.click(screen.getByRole('button',{name:'Search'}))
  // Change the mode twice to force a distinct query after the initial load.
  fireEvent.change(screen.getByLabelText('Search mode'),{target:{value:'fulltext'}})
  await screen.findByText(/Hybrid search is paused/)
  expect(vi.mocked(request).mock.calls.some(([path]) => path.includes('folder_id=7') && path.includes('limit=10'))).toBe(true)
  fireEvent.click(screen.getByRole('button',{name:'Use full-text search'}))
  expect((screen.getByLabelText('Search mode') as HTMLSelectElement).value).toBe('fulltext')
})
it('shows saved subscription, folder and limit filters as selectable controls',async () => {
  vi.mocked(request).mockImplementation(async path => {
    if (path === '/v1/pipeline') return {embed:'disabled',classify:'disabled',semantic:'disabled',watch:'disabled'}
    return {matches:[]}
  })
  render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}>
    <Search saved={{id:3,name:'Funding view',query:'funding',filters:{folder_id:7,subscription_id:5,limit:10,mode:'fulltext'}}} onOpen={vi.fn()} subscriptions={[{id:5,feed_id:1,title:'Publisher',url:'https://a.example',deleted:false} as never]} folders={[{id:7,name:'Work',parent_id:0,rev:1,deleted:false}]}/>
  </QueryClientProvider>)
  expect((screen.getByLabelText('Feed') as HTMLSelectElement).value).toBe('5')
  expect((screen.getByLabelText('Folder') as HTMLSelectElement).value).toBe('7')
  expect((screen.getByLabelText('Results per page') as HTMLSelectElement).value).toBe('10')
})
it('clears a saved filter when its control is reset to all',async () => {
  vi.mocked(request).mockImplementation(async path => {
    if (path === '/v1/pipeline') return {embed:'disabled',classify:'disabled',semantic:'disabled',watch:'disabled'}
    if (path.startsWith('/v1/search?')) return {matches:[]}
    return {}
  })
  render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}>
    <Search saved={{id:3,name:'Funding view',query:'funding',filters:{folder_id:7,subscription_id:5,limit:10,mode:'fulltext'}}} onOpen={vi.fn()} subscriptions={[{id:5,feed_id:1,title:'Publisher',url:'https://a.example',deleted:false} as never]} folders={[{id:7,name:'Work',parent_id:0,rev:1,deleted:false}]}/>
  </QueryClientProvider>)
  await waitFor(() => expect(request).toHaveBeenCalledWith('/v1/search?q=funding&mode=fulltext&subscription_id=5&folder_id=7&limit=10',expect.anything()))
  fireEvent.change(screen.getByLabelText('Feed'),{target:{value:'0'}})
  await waitFor(() => expect(request).toHaveBeenCalledWith('/v1/search?q=funding&mode=fulltext&folder_id=7&limit=10',expect.anything()))
})
it('only requests similarity on a click and hides it when embeddings is disabled',async () => {
  vi.mocked(request).mockImplementation(async path => path === '/v1/pipeline' ? {embed:'enabled'} : {matches:[],status:'paused'})
  const client = new QueryClient({defaultOptions:{queries:{retry:false}}})
  const {unmount} = render(<QueryClientProvider client={client}><MoreLikeThis entryID={4} onOpen={vi.fn()}/></QueryClientProvider>)
  const button = await screen.findByRole('button',{name:'More like this'})
  expect(request).not.toHaveBeenCalledWith('/v1/entries/4/similar',expect.anything())
  fireEvent.click(button)
  expect(await screen.findByText('Similar articles are paused.')).toBeTruthy()
  unmount()
  vi.mocked(request).mockResolvedValue({embed:'disabled'})
  render(<QueryClientProvider client={new QueryClient()}><MoreLikeThis entryID={4} onOpen={vi.fn()}/></QueryClientProvider>)
  await waitFor(() => expect(screen.queryByRole('button',{name:'More like this'})).toBeNull())
})

it('explains a paused embedding budget and keeps full-text search available',async () => {
  mount('paused')
  await screen.findByText('Hybrid search is paused. Full-text search is available.')
  await search()
  expect(request).toHaveBeenCalledWith('/v1/search?q=funding&mode=fulltext',expect.anything())
})
it.each([true,false])('renders an enabled similarity page with matches: %s',async hasMatches => {
  vi.mocked(request).mockImplementation(async path => path === '/v1/pipeline' ? {embed:'enabled'} : {matches:hasMatches ? [article] : [],status:'enabled'})
  render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}><MoreLikeThis entryID={4} onOpen={vi.fn()}/></QueryClientProvider>)
  fireEvent.click(await screen.findByRole('button',{name:'More like this'}))
  if (hasMatches) expect(await screen.findByRole('button',{name:'Funding news'})).toBeTruthy()
  else expect(await screen.findByText('No similar articles yet.')).toBeTruthy()
  expect(screen.queryByText('Similar articles are enabled.')).toBeNull()
})

it('allows stored-vector similarity while the embedding budget is paused',async () => {
  vi.mocked(request).mockImplementation(async path => path === '/v1/pipeline' ? {embed:'paused'} : {matches:[],status:'paused'})
  render(<QueryClientProvider client={new QueryClient()}><MoreLikeThis entryID={4} onOpen={vi.fn()}/></QueryClientProvider>)
  fireEvent.click(await screen.findByRole('button',{name:'More like this'}))
  expect(await screen.findByText('Similar articles are paused.')).toBeTruthy()
})

it('keeps unsubmitted search text when a filter changes',() => {
  const onRoute = vi.fn()
  const client = new QueryClient({defaultOptions:{queries:{retry:false}}})
  vi.mocked(request).mockImplementation(async path => {
    if (path === '/v1/pipeline') return {embed:'disabled',classify:'disabled',semantic:'disabled',watch:'disabled'}
    return {matches:[]}
  })
  const subscriptions = [{id:5,feed_id:1,title:'Publisher',url:'https://a.example',deleted:false} as never]
  const element = <Search route={{q:'funding'}} onRoute={onRoute} onOpen={vi.fn()} subscriptions={subscriptions}/>
  const {rerender} = render(<QueryClientProvider client={client}>{element}</QueryClientProvider>)
  fireEvent.change(screen.getByLabelText('Search your feeds'),{target:{value:'newer'}})
  fireEvent.change(screen.getByLabelText('Feed'),{target:{value:'5'}})
  expect(onRoute).toHaveBeenCalledWith({q:'funding',feed:5},true)
  rerender(<QueryClientProvider client={client}><Search route={{q:'funding',feed:5}} onRoute={onRoute} onOpen={vi.fn()} subscriptions={subscriptions}/></QueryClientProvider>)
  expect((screen.getByLabelText('Search your feeds') as HTMLInputElement).value).toBe('newer')
})

it('offers search guidance before the first query and hides it while searching',async () => {
  mount()
  expect(screen.getByText(/Search titles, full text, authors and agent notes/)).toBeTruthy()
  fireEvent.change(screen.getByLabelText('Search your feeds'),{target:{value:'funding'}})
  fireEvent.click(screen.getByRole('button',{name:'Search'}))
  await screen.findByRole('region',{name:'Article matches'})
  expect(screen.queryByText(/Search titles, full text, authors and agent notes/)).toBeNull()
})

it('marks query terms in snippets and keeps their text',async () => {
  const hit = {kind:'entry',entry_id:5,title:'Funding round',snippet:'A publisher wrote about funding today.'}
  vi.mocked(request).mockImplementation(async path => {
    if (path === '/v1/pipeline') return {embed:'disabled',classify:'disabled',semantic:'disabled',watch:'disabled'}
    if (path.startsWith('/v1/search?')) return {matches:[hit]}
    return {matches:[]}
  })
  render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}><Search onOpen={vi.fn()}/></QueryClientProvider>)
  fireEvent.change(screen.getByLabelText('Search your feeds'),{target:{value:'funding'}})
  fireEvent.click(screen.getByRole('button',{name:'Search'}))
  const region = await screen.findByRole('region',{name:'Article matches'})
  const snippet = region.querySelector('.search-snippet')
  expect(snippet?.textContent).toBe('A publisher wrote about funding today.')
  expect(snippet?.querySelector('mark')?.textContent).toBe('funding')
})

it('prefers the longest query term when terms share a prefix',async () => {
  const hit = {kind:'entry',entry_id:6,title:'Article',snippet:'An article about art.'}
  vi.mocked(request).mockImplementation(async path => {
    if (path === '/v1/pipeline') return {embed:'disabled',classify:'disabled',semantic:'disabled',watch:'disabled'}
    if (path.startsWith('/v1/search?')) return {matches:[hit]}
    return {matches:[]}
  })
  render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}><Search onOpen={vi.fn()}/></QueryClientProvider>)
  fireEvent.change(screen.getByLabelText('Search your feeds'),{target:{value:'art article'}})
  fireEvent.click(screen.getByRole('button',{name:'Search'}))
  const region = await screen.findByRole('region',{name:'Article matches'})
  const marks = region.querySelectorAll('.search-snippet mark')
  expect(Array.from(marks).map(mark => mark.textContent)).toEqual(['article','art'])
})

it('highlights a one-character query term',async () => {
  const hit = {kind:'entry',entry_id:7,title:'Zebra',snippet:'A zebra zooms.'}
  vi.mocked(request).mockImplementation(async path => {
    if (path === '/v1/pipeline') return {embed:'disabled',classify:'disabled',semantic:'disabled',watch:'disabled'}
    if (path.startsWith('/v1/search?')) return {matches:[hit]}
    return {matches:[]}
  })
  render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}><Search onOpen={vi.fn()}/></QueryClientProvider>)
  fireEvent.change(screen.getByLabelText('Search your feeds'),{target:{value:'z'}})
  fireEvent.click(screen.getByRole('button',{name:'Search'}))
  const region = await screen.findByRole('region',{name:'Article matches'})
  const snippet = region.querySelector('.search-snippet')
  expect(snippet?.textContent).toBe('A zebra zooms.')
  const marks = region.querySelectorAll('.search-snippet mark')
  expect(Array.from(marks).map(mark => mark.textContent)).toEqual(['z','z'])
})

it('marks the query terms in a snippet without interpreting its HTML',async () => {
  vi.mocked(request).mockImplementation(async path => {
    if (path === '/v1/pipeline') return {embed:'disabled'}
    if (path.startsWith('/v1/search?')) return {matches:[{kind:'entry',entry_id:4,title:'Funding news',snippet:'Funding <img src="cover.png" alt="Cover"> news'}]}
    return {matches:[]}
  })
  render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}><Search onOpen={vi.fn()}/></QueryClientProvider>)
  fireEvent.change(screen.getByLabelText('Search your feeds'),{target:{value:'funding'}})
  fireEvent.click(screen.getByRole('button',{name:'Search'}))
  const region = await screen.findByRole('region',{name:'Article matches'})
  const snippet = region.querySelector('.search-snippet')!
  expect(snippet.textContent).toBe('Funding <img src="cover.png" alt="Cover"> news')
  expect(snippet.querySelectorAll('img')).toHaveLength(0)
  expect([...snippet.querySelectorAll('mark')].map(mark => mark.textContent)).toEqual(['Funding'])
})

it('shows the source feed on each result',async () => {
  vi.mocked(request).mockImplementation(async path => {
    if (path === '/v1/pipeline') return {embed:'disabled',classify:'disabled',semantic:'disabled',watch:'disabled'}
    if (path.startsWith('/v1/search?')) return {matches:[{kind:'entry',entry_id:4,subscription_id:7,title:'Funding news',snippet:'Publisher text'}]}
    return {matches:[]}
  })
  render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}>
    <Search onOpen={vi.fn()} subscriptions={[{id:7,title:'Harbour Notes',url:'https://example.test/feed',deleted:false} as Subscription]}/>
  </QueryClientProvider>)
  fireEvent.change(screen.getByLabelText('Search your feeds'),{target:{value:'funding'}})
  fireEvent.click(screen.getByRole('button',{name:'Search'}))
  const articles = await screen.findByRole('region',{name:'Article matches'})
  expect(within(articles).getByText('Harbour Notes')).toBeTruthy()
})

it('aborts a result lookup on unmount and never opens after the page is left',async () => {
  let resolveEntries: (value: unknown) => void = () => {}
  const entries = new Promise(resolve => { resolveEntries = resolve })
  vi.mocked(request).mockImplementation(async (path) => {
    if (path === '/v1/pipeline') return {embed:'disabled'}
    if (path.startsWith('/v1/search?')) return {matches:[article]}
    if (path.startsWith('/v1/entries?')) return entries
    return {}
  })
  const onOpen = vi.fn()
  const view = render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}><Search onOpen={onOpen}/></QueryClientProvider>)
  await search()
  fireEvent.click(screen.getByRole('button',{name:'Funding news'}))
  await waitFor(() => expect(vi.mocked(request).mock.calls.some(([path]) => String(path).startsWith('/v1/entries?ids=4'))).toBe(true))
  const call = vi.mocked(request).mock.calls.find(([path]) => String(path).startsWith('/v1/entries?ids=4'))!
  const signal = (call[1] as RequestInit).signal!
  expect(signal.aborted).toBe(false)
  view.unmount()
  expect(signal.aborted).toBe(true)
  resolveEntries({entries:[{id:4,title:'Funding news'}]})
  await entries
  await Promise.resolve();await Promise.resolve()
  expect(onOpen).not.toHaveBeenCalled()
})

it('ignores a late result when the route changed while it was loading',async () => {
  history.replaceState({}, '', '/search?q=funding')
  let resolveEntries: (value: unknown) => void = () => {}
  const entries = new Promise(resolve => { resolveEntries = resolve })
  vi.mocked(request).mockImplementation(async (path) => {
    if (path === '/v1/pipeline') return {embed:'disabled'}
    if (path.startsWith('/v1/search?')) return {matches:[article]}
    if (path.startsWith('/v1/entries?')) return entries
    return {}
  })
  const onOpen = vi.fn()
  try {
    render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}><Search onOpen={onOpen}/></QueryClientProvider>)
    await search()
    fireEvent.click(screen.getByRole('button',{name:'Funding news'}))
    await waitFor(() => expect(vi.mocked(request).mock.calls.some(([path]) => String(path).startsWith('/v1/entries?ids=4'))).toBe(true))
    history.pushState({}, '', '/feeds')
    resolveEntries({entries:[{id:4,title:'Funding news'}]})
    await entries
    await Promise.resolve();await Promise.resolve()
    expect(onOpen).not.toHaveBeenCalled()
  } finally {
    history.replaceState({}, '', '/')
  }
})
