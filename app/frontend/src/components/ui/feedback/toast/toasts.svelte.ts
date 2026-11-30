type ToastKind = 'default' | 'error'

interface Toast {
  id: number
  kind: ToastKind
  text: string
}

const DISMISS_DELAY_MS = 3500

export const toasts = $state<Toast[]>([])

let nextId = 0

export const showToast = (text: string, kind: ToastKind = 'default') => {
  const id = nextId++
  toasts.push({ id, kind, text })
  setTimeout(() => {
    const index = toasts.findIndex((toast) => toast.id === id)
    if (index !== -1) {
      toasts.splice(index, 1)
    }
  }, DISMISS_DELAY_MS)
}
