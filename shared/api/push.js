// Phone notifications that arrive even when the app is closed or the phone is locked (Web Push).
// Needs https (or localhost). On an iPhone it works only after "Add to Home Screen", an Apple rule.

export const pushSupported = () => window.isSecureContext && 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window
export const pushPermission = () => (pushSupported() ? Notification.permission : 'unsupported') // default | granted | denied | unsupported

const bytes = (b64) => Uint8Array.from(atob(b64.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0))
const same = (buf, arr) => !!buf && buf.byteLength === arr.length && new Uint8Array(buf).every((v, i) => v === arr[i])

async function worker() {
  // the built app registers its own worker (it includes push-sw.js); in development only the small one runs
  if (!import.meta.env?.PROD) await navigator.serviceWorker.register('/push-sw.js')
  return Promise.race([
    navigator.serviceWorker.ready,
    new Promise((_, no) => setTimeout(() => no(new Error('Notifications are not ready yet. Please reload the page and try again.')), 10000)),
  ])
}

/**
 * Asks for permission (call it from a tap) and subscribes this phone.
 * key: the server's public push key. save(sub): sends { endpoint, keys } to our API.
 * Returns the permission; on 'granted' the phone is subscribed.
 */
export async function enablePush(key, save) {
  if (!pushSupported()) return 'unsupported'
  const answer = await Notification.requestPermission()
  if (answer !== 'granted') return answer
  const reg = await worker()
  const k = bytes(key)
  let sub = await reg.pushManager.getSubscription()
  if (sub && !same(sub.options.applicationServerKey, k)) { await sub.unsubscribe(); sub = null }
  sub ||= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: k })
  const { endpoint, keys } = sub.toJSON()
  await save({ endpoint, keys })
  return 'granted'
}

/** Stops notifications on this phone. Returns the endpoint that was removed. */
export async function disablePush() {
  if (!pushSupported()) return
  const reg = await navigator.serviceWorker.getRegistration()
  await (await reg?.pushManager.getSubscription())?.unsubscribe()
}
