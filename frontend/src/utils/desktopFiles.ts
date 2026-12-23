export type DesktopImportKind = 'targets' | 'oids' | 'mib'

export type PickedDesktopFile = {
  name: string
  contentBase64: string
}

type DesktopFileBridge = {
  PickImportFiles?: (kind: DesktopImportKind) => Promise<PickedDesktopFile[] | null | undefined>
}

type WindowWithBridge = Window & {
  go?: {
    main?: {
      DesktopBridge?: DesktopFileBridge
    }
  }
}

function desktopBridge(): DesktopFileBridge | undefined {
  if (typeof window === 'undefined') return undefined
  return (window as WindowWithBridge).go?.main?.DesktopBridge
}

export function hasDesktopFileBridge() {
  return typeof desktopBridge()?.PickImportFiles === 'function'
}

function base64ToFile(item: PickedDesktopFile): File {
  const binary = atob(item.contentBase64 ?? '')
  const bytes = new Uint8Array(binary.length)
  for (let index = 0; index < binary.length; index++) {
    bytes[index] = binary.charCodeAt(index)
  }
  return new File([bytes], item.name)
}

// Returns undefined when no desktop bridge is available (plain browser mode),
// an empty array when the user cancels the native dialog, or the picked files.
export async function pickDesktopImportFiles(kind: DesktopImportKind): Promise<File[] | undefined> {
  const bridge = desktopBridge()
  if (typeof bridge?.PickImportFiles !== 'function') return undefined
  const picked = await bridge.PickImportFiles(kind)
  if (!picked || !picked.length) return []
  return picked.map(base64ToFile)
}

export function pickBrowserFiles(accept: string, multiple = false): Promise<File[]> {
  return new Promise((resolve) => {
    const input = document.createElement('input')
    input.type = 'file'
    input.accept = accept
    input.multiple = multiple
    input.style.position = 'fixed'
    input.style.left = '-9999px'
    input.style.width = '1px'
    input.style.height = '1px'
    input.style.opacity = '0'
    document.body.appendChild(input)

    let settled = false
    let focusTimer = 0
    const finish = (files: File[]) => {
      if (settled) return
      settled = true
      window.clearTimeout(focusTimer)
      window.removeEventListener('focus', onWindowFocus)
      input.remove()
      resolve(files)
    }
    const onWindowFocus = () => {
      // Some browsers do not dispatch the cancel event; after the dialog closes
      // and the window regains focus, treat an empty selection as cancelled.
      window.clearTimeout(focusTimer)
      focusTimer = window.setTimeout(() => {
        if (!settled && !(input.files && input.files.length)) finish([])
      }, 300)
    }
    input.addEventListener('change', () => finish([...(input.files ?? [])]))
    input.addEventListener('cancel', () => finish([]))
    window.addEventListener('focus', onWindowFocus)
    input.click()
  })
}
