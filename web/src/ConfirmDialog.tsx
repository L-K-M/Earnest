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
export function ConfirmDialog({options, onClose}: {options: ConfirmOptions; onClose: () => void}) {
  const node = useRef<HTMLDialogElement>(null)
  const cancel = useRef<HTMLButtonElement>(null)
  const opener = useRef<HTMLElement | null>(null)
  const ids = useId()

  useEffect(() => {
    const dialog = node.current
    if (!dialog) return
    opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    if (!dialog.open) dialog.showModal()
    cancel.current?.focus()
  }, [])

  function closed() {
    const target = opener.current
    if (target?.isConnected) target.focus({preventScroll: true})
    onClose()
  }

  async function confirm() {
    node.current?.close()
    await options.onConfirm()
  }

  return <dialog ref={node} className="confirm-dialog" aria-labelledby={`${ids}-title`} aria-describedby={`${ids}-message`} onClose={closed} onClick={event => {if (event.target === node.current) node.current?.close()}}>
    <h3 id={`${ids}-title`}>{options.title}</h3>
    <div id={`${ids}-message`}>{options.message}</div>
    <p className="button-row">
      <button ref={cancel} type="button" onClick={() => node.current?.close()}>Cancel</button>
      <button type="button" className="primary" onClick={() => {void confirm()}}>{options.confirmLabel}</button>
    </p>
  </dialog>
}
