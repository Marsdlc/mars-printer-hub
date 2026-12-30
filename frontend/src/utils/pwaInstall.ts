export const PWA_INSTALL_DISMISSED_STORAGE_KEY = 'mars-printer-hub:pwa-install-dismissed'

export function isStandaloneDisplay(displayModeStandalone: boolean, navigatorStandalone = false) {
  return displayModeStandalone || navigatorStandalone
}

/** 是否从主屏幕以应用方式打开 */
export function isInstalledApp() {
  const navigatorWithStandalone = navigator as Navigator & { standalone?: boolean }
  return isStandaloneDisplay(
    window.matchMedia('(display-mode: standalone)').matches,
    navigatorWithStandalone.standalone,
  )
}

export function isIosSafari(userAgent: string, platform = '', maxTouchPoints = 0) {
  const isIosDevice = /iphone|ipad|ipod/i.test(userAgent)
    || (platform === 'MacIntel' && maxTouchPoints > 1)
  const isSafari = /safari/i.test(userAgent) && !/crios|fxios|edgios|opios/i.test(userAgent)

  return isIosDevice && isSafari
}
