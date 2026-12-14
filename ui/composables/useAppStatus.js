// Statuses of an application, see internal/containerapps/status.go. They are explained where the
// list of containers does not show the reason.
const statuses = {
  running: { class: 'bg-green-500 text-white', help: '' },
  starting: { class: 'bg-blue-500 text-white', help: '' },
  degraded: { class: 'bg-orange-500 text-white', help: '' },
  restarting: { class: 'bg-orange-500 text-white', help: 'The app crashes and is restarted again and again' },
  crashed: { class: 'bg-red-500 text-white', help: '' },
  stopped: { class: 'bg-gray-500 text-white', help: '' },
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

export const formatBytes = (bytes) => {
  if (bytes < 1024 * 1024) return `${Math.ceil(bytes / 1024)} KB`
  const mb = bytes / 1024 / 1024
  return mb < 1024 ? `${mb.toFixed(mb < 10 ? 1 : 0)} MB` : `${(mb / 1024).toFixed(1)} GB`
}

// A container's state in words and as a text color
export const getContainerState = (c) => {
  if (c.oom_killed) return 'out of memory'
  if (c.health) return c.health === 'starting' ? 'starting' : c.health
  if (c.state === 'exited') return c.exit_code ? `exited with code ${c.exit_code}` : 'exited'
  return c.state
}
export const getContainerClass = (c) => {
  if (c.oom_killed || c.health === 'unhealthy' || ['restarting', 'dead'].includes(c.state)) return 'text-error'
  if (c.state === 'running') return c.health === 'starting' ? 'text-info' : 'text-success'
  return c.exit_code && ![130, 137, 143].includes(c.exit_code) ? 'text-error' : 'text-base-content/60'
}
