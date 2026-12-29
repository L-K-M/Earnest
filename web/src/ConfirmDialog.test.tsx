// @vitest-environment jsdom
import {afterEach, expect, it, vi} from 'vitest'
import {cleanup, fireEvent, render, screen, waitFor} from '@testing-library/react'
import {ConfirmDialog, type ConfirmOptions} from './ConfirmDialog'

afterEach(() => {cleanup()})

function mount(options: ConfirmOptions, onClose = vi.fn()) {
  // jsdom does not implement showModal; stub it like the app tests do.
  HTMLDialogElement.prototype.showModal = function() {this.setAttribute('open', '')}
  HTMLDialogElement.prototype.close = function() {this.removeAttribute('open'); this.dispatchEvent(new Event('close'))}
  return {...render(<ConfirmDialog options={options} onClose={onClose} />), onClose}
}

it('shows the title, message and confirm label in a modal dialog', () => {
  mount({title: 'Delete folder', message: <p>Delete folder “Tech”?</p>, confirmLabel: 'Delete', onConfirm: vi.fn()})
  const dialog = screen.getByRole('dialog')
  expect(dialog.getAttribute('open')).not.toBeNull()
  expect(screen.getByText('Delete folder')).toBeTruthy()
  expect(screen.getByText('Delete folder “Tech”?')).toBeTruthy()
  expect(screen.getByRole('button', {name: 'Delete'})).toBeTruthy()
  expect(screen.getByRole('button', {name: 'Cancel'})).toBeTruthy()
})

it('calls onConfirm and closes when the confirm button is clicked', async () => {
  const onConfirm = vi.fn().mockResolvedValue(undefined)
  const {onClose} = mount({title: 'Delete', message: <p>Sure?</p>, confirmLabel: 'Delete', onConfirm})
  fireEvent.click(screen.getByRole('button', {name: 'Delete'}))
  await waitFor(() => expect(onConfirm).toHaveBeenCalledTimes(1))
  await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
})

it('closes without confirming when Cancel is clicked', async () => {
  const onConfirm = vi.fn()
  const {onClose} = mount({title: 'Delete', message: <p>Sure?</p>, confirmLabel: 'Delete', onConfirm})
  fireEvent.click(screen.getByRole('button', {name: 'Cancel'}))
  await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
  expect(onConfirm).not.toHaveBeenCalled()
})

it('focuses Cancel first so a stray Enter is always safe', () => {
  mount({title: 'Delete', message: <p>Sure?</p>, confirmLabel: 'Delete', onConfirm: vi.fn()})
  expect(document.activeElement?.textContent).toBe('Cancel')
})

it('is labelled by its title and described by its message', () => {
  mount({title: 'Delete folder', message: <p>Feeds move to No folder.</p>, confirmLabel: 'Delete', onConfirm: vi.fn()})
  const dialog = screen.getByRole('dialog')
  const titleId = dialog.getAttribute('aria-labelledby')
  const messageId = dialog.getAttribute('aria-describedby')
  expect(titleId).toBeTruthy()
  expect(messageId).toBeTruthy()
  expect(document.getElementById(titleId!)?.textContent).toBe('Delete folder')
  expect(document.getElementById(messageId!)?.textContent).toBe('Feeds move to No folder.')
})

it('treats Escape as "no" and does not confirm', async () => {
  const onConfirm = vi.fn()
  const {onClose} = mount({title: 'Delete', message: <p>Sure?</p>, confirmLabel: 'Delete', onConfirm})
  const dialog = screen.getByRole('dialog')
  fireEvent.keyDown(dialog, {key: 'Escape'})
  // jsdom does not implement the dialog cancel event; dispatch close directly.
  fireEvent(dialog, new Event('close'))
  await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
  expect(onConfirm).not.toHaveBeenCalled()
})

it('treats a backdrop click as "no" and does not confirm', async () => {
  const onConfirm = vi.fn()
  const {onClose} = mount({title: 'Delete', message: <p>Sure?</p>, confirmLabel: 'Delete', onConfirm})
  const dialog = screen.getByRole('dialog')
  // A click on the dialog element itself (not its children) is a backdrop click.
  fireEvent.click(dialog)
  await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
  expect(onConfirm).not.toHaveBeenCalled()
})

it('returns focus to the control that opened the dialog', async () => {
  const opener = document.createElement('button')
  opener.textContent = 'Open'
  document.body.appendChild(opener)
  opener.focus()
  const {onClose} = mount({title: 'Delete', message: <p>Sure?</p>, confirmLabel: 'Delete', onConfirm: vi.fn()})
  fireEvent.click(screen.getByRole('button', {name: 'Cancel'}))
  await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
  expect(document.activeElement).toBe(opener)
  document.body.removeChild(opener)
})

it('a second Enter on the focused Cancel button does not confirm', async () => {
  const onConfirm = vi.fn()
  mount({title: 'Delete', message: <p>Sure?</p>, confirmLabel: 'Delete', onConfirm})
  // Cancel is focused; pressing Enter activates Cancel, not the confirm button.
  expect(document.activeElement?.textContent).toBe('Cancel')
  fireEvent.keyDown(document.activeElement!, {key: 'Enter'})
  fireEvent.click(document.activeElement!)
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(onConfirm).not.toHaveBeenCalled()
})
