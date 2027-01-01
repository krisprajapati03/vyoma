// Runs in the background on the phone, also when the page is closed: shows a notification and opens the app on tap.
self.addEventListener('push', (e) => {
  let m = {}
  try { m = e.data.json() } catch { /* a notification must be shown anyway, a browser rule */ }
  e.waitUntil(self.registration.showNotification(m.title || 'New update', {
    body: m.body || '', tag: m.tag || undefined, renotify: !!m.tag, icon: '/icons/icon-192.png', badge: '/icons/icon-192.png',
    vibrate: [200, 100, 200, 100, 200], data: { url: m.url || '/' },
  }))
})

self.addEventListener('notificationclick', (e) => {
  e.notification.close()
  const url = new URL(e.notification.data?.url || '/', self.location.origin)
  if (url.origin !== self.location.origin) return
  e.waitUntil((async () => {
    const pages = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
    const open = pages.find((p) => new URL(p.url).pathname === url.pathname) || (url.pathname === '/' && pages[0])
    return open ? open.focus() : self.clients.openWindow(url.href)
  })())
})
