import {useEffect, useId, useRef, type ReactNode} from 'react'

export type ConfirmOptions = {
  title: string
  message: ReactNode
  confirmLabel: string
  onConfirm: () => unknown | Promise<unknown>
}

// A styled replacement for window.confirm. The dialog is modal, labelled,
// closes on Escape and backdrop click, and returns focus to the control that
// opened it. Cancel is the default focus so a stray Enter is always safe.
// onClose receives whether the action was confirmed, so a caller can await
// the result as a promise.
export function ConfirmDialog({options, onClose}: {options: ConfirmOptions; onClose: (confirmed: boolean) => void}) {
  const node = useRef<HTMLDialogElement>(null)
  const cancelButton = useRef<HTMLButtonElement>(null)
  const opener = useRef<HTMLElement | null>(null)
  const closeReason = useRef<'confirm' | 'cancel' | null>(null)
  const ids = useId()

  useEffect(() => {
    const dialog = node.current
    if (!dialog) return
    opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    if (!dialog.open) dialog.showModal()
    cancelButton.current?.focus()
  }, [])

  function closed() {
    const confirmed = closeReason.current === 'confirm'
    closeReason.current = null
    const target = opener.current
    if (target?.isConnected) target.focus({preventScroll: true})
    onClose(confirmed)
  }

  async function confirm() {
    closeReason.current = 'confirm'
    node.current?.close()
    await options.onConfirm()
  }

  function cancel() {
    closeReason.current = 'cancel'
    node.current?.close()
  }

  return <dialog ref={node} className="confirm-dialog" aria-labelledby={`${ids}-title`} aria-describedby={`${ids}-message`} onClose={closed} onCancel={() => {closeReason.current = 'cancel'}} onClick={event => {if (event.target === node.current) cancel()}}>
    <h3 id={`${ids}-title`}>{options.title}</h3>
    <div id={`${ids}-message`}>{options.message}</div>
    <p className="button-row">
      <button ref={cancelButton} type="button" onClick={cancel}>Cancel</button>
      <button type="button" className="primary" onClick={() => {void confirm()}}>{options.confirmLabel}</button>
    </p>
  </dialog>
}
