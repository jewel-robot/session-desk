import type { ObjectDirective } from 'vue'

const tooltipID = 'session-desk-tooltip'
const hoverDelay = 350
const leaveDelay = 160

type Trigger = {
  el: HTMLElement
  text: string
  cleanup: () => void
}

let active: Trigger | undefined
let pending: Trigger | undefined
let bubble: HTMLDivElement | undefined
let openTimer: ReturnType<typeof setTimeout> | undefined
let closeTimer: ReturnType<typeof setTimeout> | undefined
const triggers = new WeakMap<HTMLElement, Trigger>()

function cancelOpen(trigger?: Trigger) {
  if (trigger && trigger !== pending) return
  clearTimeout(openTimer)
  pending = undefined
}

function cancelClose() {
  clearTimeout(closeTimer)
}

function hide() {
  cancelClose()
  if (active) {
    const el = active.el
    const ids = (el.getAttribute('aria-describedby') || '').split(/\s+/).filter(id => id && id !== tooltipID)
    if (ids.length) el.setAttribute('aria-describedby', ids.join(' '))
    else el.removeAttribute('aria-describedby')
  }
  bubble?.remove()
  bubble = undefined
  active = undefined
}

function dismiss() {
  cancelOpen()
  hide()
}

function scheduleClose() {
  cancelClose()
  closeTimer = setTimeout(hide, leaveDelay)
}

function place(el: HTMLElement, tip: HTMLDivElement) {
  const margin = 8
  const gap = 6
  const rect = el.getBoundingClientRect()
  const { width, height } = tip.getBoundingClientRect()
  const below = rect.bottom + gap
  const above = rect.top - gap - height
  const top = below + height <= window.innerHeight - margin || above < margin ? below : above
  const left = rect.left + (rect.width - width) / 2
  tip.style.top = Math.max(margin, Math.min(top, window.innerHeight - height - margin)) + 'px'
  tip.style.left = Math.max(margin, Math.min(left, window.innerWidth - width - margin)) + 'px'
}

function describe(trigger: Trigger) {
  const { el, text } = trigger
  if (el.getAttribute('aria-label') === text || el.textContent?.trim() === text) return
  const ids = new Set((el.getAttribute('aria-describedby') || '').split(/\s+/).filter(Boolean))
  ids.add(tooltipID)
  el.setAttribute('aria-describedby', [...ids].join(' '))
}

function show(trigger: Trigger) {
  cancelOpen()
  if (!trigger.text || !trigger.el.isConnected || !trigger.el.getClientRects().length) return
  if (active === trigger) { cancelClose(); return }
  hide()
  active = trigger
  bubble = document.createElement('div')
  bubble.id = tooltipID
  bubble.className = 'app-tooltip'
  bubble.setAttribute('role', 'tooltip')
  bubble.textContent = trigger.text
  bubble.addEventListener('pointerenter', cancelClose)
  bubble.addEventListener('pointerleave', () => {
    if (!trigger.el.matches(':focus-visible, :hover')) scheduleClose()
  })
  document.body.append(bubble)
  place(trigger.el, bubble)
  describe(trigger)
}

export const tooltip: ObjectDirective<HTMLElement, string | undefined> = {
  mounted(el, { value }) {
    const trigger: Trigger = { el, text: value || '', cleanup }
    function enter(event: PointerEvent) {
      if (event.pointerType === 'touch') return
      if (active === trigger) { cancelClose(); return }
      cancelOpen()
      if (!trigger.text) return
      pending = trigger
      openTimer = setTimeout(() => show(trigger), hoverDelay)
    }
    function leave() {
      cancelOpen(trigger)
      if (active === trigger && !el.matches(':focus-visible')) scheduleClose()
    }
    function focus() {
      if (el.matches(':focus-visible')) show(trigger)
    }
    function blur() {
      cancelOpen(trigger)
      if (active === trigger && !el.matches(':hover') && !bubble?.matches(':hover')) hide()
    }
    function cleanup() {
      cancelOpen(trigger)
      if (active === trigger) hide()
      el.removeEventListener('pointerenter', enter)
      el.removeEventListener('pointerleave', leave)
      el.removeEventListener('focus', focus)
      el.removeEventListener('blur', blur)
    }
    triggers.set(el, trigger)
    el.addEventListener('pointerenter', enter)
    el.addEventListener('pointerleave', leave)
    el.addEventListener('focus', focus)
    el.addEventListener('blur', blur)
  },
  updated(el, { value }) {
    const trigger = triggers.get(el)
    if (!trigger || trigger.text === (value || '')) return
    trigger.text = value || ''
    if (trigger !== active || !bubble) return
    if (!trigger.text) { hide(); return }
    bubble.textContent = trigger.text
    place(el, bubble)
  },
  beforeUnmount(el) {
    triggers.get(el)?.cleanup()
    triggers.delete(el)
  },
}

window.addEventListener('keydown', event => { if (event.key === 'Escape') dismiss() }, true)
window.addEventListener('pointerdown', dismiss, true)
window.addEventListener('contextmenu', dismiss, true)
window.addEventListener('scroll', dismiss, true)
window.addEventListener('resize', dismiss)
window.addEventListener('blur', dismiss)
