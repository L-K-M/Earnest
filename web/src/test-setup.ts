// jsdom does not implement the dialog API, and the ConfirmDialog and the
// command palette cannot open without it. Every jsdom test environment gets
// the same stub here; tests only assert the open attribute or click the
// dialog's buttons. Node-environment tests have no DOM and must keep working.
if (typeof HTMLDialogElement !== 'undefined') {
  HTMLDialogElement.prototype.showModal = function() {this.setAttribute('open', '')}
  HTMLDialogElement.prototype.close = function() {this.removeAttribute('open'); this.dispatchEvent(new Event('close'))}
}
