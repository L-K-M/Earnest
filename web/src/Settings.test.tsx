// @vitest-environment jsdom
import {afterEach,expect,it,vi} from 'vitest'
import {cleanup,fireEvent,render,screen,waitFor,within} from '@testing-library/react'
import {Settings,defaultSettings,settingsInput,withoutFeedOverride} from './Settings'
import {request} from './request'
vi.mock('./request',()=>({request:vi.fn()}))
afterEach(()=>{cleanup();vi.clearAllMocks()})
it('describes reading mode as river list behaviour rather than a river that ends',()=>{
  render(<Settings settings={defaultSettings} onSaved={vi.fn()} />)
  const select = screen.getByLabelText('River lists')
  expect(within(select).getByRole('option',{name:'Resume where you left off'})).toBeTruthy()
  expect(within(select).getByRole('option',{name:'Keep unread counts'})).toBeTruthy()
  expect(screen.getByText(/These settings change river lists such as All articles/)).toBeTruthy()
})
it('saves settings without sending the read-only revision back to strict API validation',async()=>{
  const onSaved=vi.fn()
  vi.mocked(request).mockResolvedValue({...defaultSettings,rev:12,single_key_shortcuts:false})
  render(<Settings settings={{...defaultSettings,rev:11}} onSaved={onSaved}/> )
  fireEvent.click(screen.getByLabelText('Single-key shortcuts'))
  fireEvent.click(screen.getByRole('button',{name:'Save settings'}))
  await waitFor(()=>expect(onSaved).toHaveBeenCalled())
  const call=vi.mocked(request).mock.calls[0]
  const body=JSON.parse(String(call[1]?.body)) as Record<string,unknown>
  expect(body.single_key_shortcuts).toBe(false)
  expect(body).not.toHaveProperty('rev')
  expect(body.op_id).toEqual(expect.any(String))
})
it('saves the unread-only preference independently of unread-count display', async () => {
  const saved = {...defaultSettings, show_only_unread: true, rev: 12}
  vi.mocked(request).mockResolvedValue(saved)
  const onSaved = vi.fn()
  render(<Settings settings={defaultSettings} onSaved={onSaved} />)
  fireEvent.click(screen.getByLabelText('Show only unread by default'))
  fireEvent.click(screen.getByRole('button', {name: 'Save settings'}))
  await waitFor(() => expect(onSaved).toHaveBeenCalledWith(saved))
  const body = JSON.parse(String(vi.mocked(request).mock.calls[0][1]?.body))
  expect(body.show_only_unread).toBe(true)
  expect(body.reading_mode).toBe('river')
})
it('explains the saved default and the temporary reader override',()=>{
  render(<Settings settings={defaultSettings} onSaved={vi.fn()} />)
  const help = screen.getByText(/Show all and Show only unread above the article list/)
  expect(help.textContent).toContain('reloading or signing out restores this default')
  expect(help.textContent).toContain('Later, Kept, Done and search')
})
it('preserves feed overrides while replacing account preferences',()=>{
  expect(settingsInput({...defaultSettings,rev:12,feed_overrides:{'9':{measure:72}}},'save')).toEqual({...defaultSettings,feed_overrides:{'9':{measure:72}},op_id:'save'})
})

it('restores the last value when a numeric field is left empty',()=>{
  vi.mocked(request).mockResolvedValue(defaultSettings)
  render(<Settings settings={defaultSettings} onSaved={vi.fn()} />)
  const decay = screen.getByLabelText('Days Today feeds stay in the river') as HTMLInputElement
  fireEvent.change(decay,{target:{value:''}})
  expect(decay.value).toBe('')
  fireEvent.blur(decay)
  expect(decay.value).toBe(String(defaultSettings.today_decay_days))
  const measure = screen.getByLabelText('Measure (characters)') as HTMLInputElement
  fireEvent.change(measure,{target:{value:''}})
  expect(measure.value).toBe('')
  fireEvent.blur(measure)
  expect(measure.value).toBe(String(defaultSettings.measure))
  // The draft never became dirty, so the saved document is not sent at all.
  fireEvent.click(screen.getByRole('button',{name:'Save settings'}))
  expect(request).not.toHaveBeenCalled()
})

it('adopts an external numeric setting change while focused without editing',()=>{
  const onSaved=vi.fn()
  const {rerender}=render(<Settings settings={defaultSettings} onSaved={onSaved}/>)
  const decay = screen.getByLabelText('Days Today feeds stay in the river') as HTMLInputElement
  fireEvent.focus(decay)
  rerender(<Settings settings={{...defaultSettings,today_decay_days:7}} onSaved={onSaved}/>)
  expect(decay.value).toBe('7')
})

it('lets a cleared field be replaced with a new number and clamps it on blur',async()=>{
  vi.mocked(request).mockResolvedValue({...defaultSettings,today_decay_days:7,measure:70})
  render(<Settings settings={defaultSettings} onSaved={vi.fn()} />)
  const decay = screen.getByLabelText('Days Today feeds stay in the river') as HTMLInputElement
  fireEvent.change(decay,{target:{value:''}})
  fireEvent.change(decay,{target:{value:'7'}})
  fireEvent.blur(decay)
  const measure = screen.getByLabelText('Measure (characters)') as HTMLInputElement
  fireEvent.change(measure,{target:{value:''}})
  fireEvent.change(measure,{target:{value:'70'}})
  fireEvent.blur(measure)
  fireEvent.click(screen.getByRole('button',{name:'Save settings'}))
  await waitFor(()=>expect(request).toHaveBeenCalled())
  const body = JSON.parse(String(vi.mocked(request).mock.calls[0][1]?.body))
  expect(body.today_decay_days).toBe(7)
  expect(body.measure).toBe(70)
})

it('clamps an out-of-range number before saving',async()=>{
  vi.mocked(request).mockResolvedValue({...defaultSettings,today_decay_days:365})
  render(<Settings settings={defaultSettings} onSaved={vi.fn()} />)
  const decay = screen.getByLabelText('Days Today feeds stay in the river') as HTMLInputElement
  fireEvent.change(decay,{target:{value:'500'}})
  fireEvent.blur(decay)
  expect(decay.value).toBe('365')
  fireEvent.click(screen.getByRole('button',{name:'Save settings'}))
  await waitFor(()=>expect(request).toHaveBeenCalled())
  const body = JSON.parse(String(vi.mocked(request).mock.calls[0][1]?.body))
  expect(body.today_decay_days).toBe(365)
})
it('withoutFeedOverride removes only the given feed and leaves the rest',()=>{
  const settings={...defaultSettings,feed_overrides:{'9':{measure:72},'4':{theme:'dark' as const}}}
  const next=withoutFeedOverride(settings,'9')
  expect(next.feed_overrides).toEqual({'4':{theme:'dark'}})
  expect(settings.feed_overrides['9']).toEqual({measure:72}) // input not mutated
})
it('withoutFeedOverride is a no-op when the feed has no override',()=>{
  const settings={...defaultSettings,feed_overrides:{'9':{measure:72}}}
  expect(withoutFeedOverride(settings,'4')).toBe(settings)
})
