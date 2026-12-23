// Minimal typings for the runtime object Wails injects into the desktop WebView.
// The same bundle is served to browsers, where `window.runtime` is undefined.
export type DesktopRuntime = {
  WindowMinimise: () => void
  WindowToggleMaximise: () => void
  WindowIsMaximised: () => boolean
  Quit: () => void
}

declare global {
  interface Window {
    runtime?: Partial<DesktopRuntime>
  }
}

export function desktopRuntime(): Partial<DesktopRuntime> | undefined {
  if (typeof window === 'undefined') return undefined
  const runtime = window.runtime
  if (!runtime || typeof runtime.WindowMinimise !== 'function' || typeof runtime.Quit !== 'function') return undefined
  return runtime
}
