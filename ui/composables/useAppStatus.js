// Statuses of an application, see internal/containerapps/status.go. They are explained where the
// list of containers does not show the reason.
const statuses = {
  running: { class: 'bg-success text-success-content', help: '' },
  starting: { class: 'bg-info text-info-content', help: '' },
  degraded: { class: 'bg-warning text-warning-content', help: '' },
  restarting: { class: 'bg-warning text-warning-content', help: 'The app crashes and is restarted again and again' },
  crashed: { class: 'bg-error text-error-content', help: '' },
  stopped: { class: 'bg-neutral text-neutral-content', help: '' },
  unknown: { class: 'bg-neutral text-neutral-content', help: 'Docker is not reachable' },
  installing: { class: 'bg-info text-info-content', help: 'The app is being installed' },
  failed: { class: 'bg-error text-error-content', help: 'The installation failed' },
  installed: { class: 'bg-info text-info-content', help: '' },
}

// The theme's content colors keep the text readable on each background

// Statuses in which containers run, so that the app can be stopped
const activeStatuses = ['running', 'starting', 'degraded', 'restarting']

export const appStatuses = Object.keys(statuses)
export const getStatusClass = (status) => statuses[status]?.class || 'bg-neutral text-neutral-content'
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
