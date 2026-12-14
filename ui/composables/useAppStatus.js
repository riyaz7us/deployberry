// Statuses of an application, see internal/containerapps/status.go
const statuses = {
  running: { class: 'bg-green-500 text-white', help: 'All containers are running' },
  starting: { class: 'bg-blue-500 text-white', help: 'Running, but a health check has not passed yet' },
  degraded: { class: 'bg-orange-500 text-white', help: 'A part of the app is down or unhealthy' },
  restarting: { class: 'bg-orange-500 text-white', help: 'The app crashes and is restarted again and again' },
  crashed: { class: 'bg-red-500 text-white', help: 'The app was stopped by an error' },
  stopped: { class: 'bg-gray-500 text-white', help: 'The app is stopped' },
  unknown: { class: 'bg-gray-500 text-white', help: 'Docker is not reachable' },
  installing: { class: 'bg-blue-500 text-white', help: 'The app is being installed' },
  failed: { class: 'bg-red-500 text-white', help: 'The installation failed' },
  installed: { class: 'bg-blue-500 text-white', help: '' },
}

// Statuses in which containers run, so that the app can be stopped
const activeStatuses = ['running', 'starting', 'degraded', 'restarting']

export const appStatuses = Object.keys(statuses)
export const getStatusClass = (status) => statuses[status]?.class || 'bg-gray-500 text-white'
export const getStatusHelp = (status) => statuses[status]?.help || ''
export const isAppActive = (status) => activeStatuses.includes(status)

// Calls onStatuses with a map of application ID to status, at first and after every change,
// for as long as the calling component is shown.
export const useLiveAppStatuses = (onStatuses) => {
  const { $sseConnect } = useNuxtApp()
  let connection = null
  onMounted(() => {
    connection = $sseConnect('/applications/status/stream', (data) => {
      onStatuses(new Map(JSON.parse(data).map(app => [app.id, app.status])))
    })
  })
  onBeforeUnmount(() => connection?.close())
}
