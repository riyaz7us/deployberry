// All live data comes through one connection per browser tab. It carries the topics that the
// components on screen ask for, and is closed while there are none or the tab is hidden.
//
// Topics: "server" (resource usage of the server), "apps" (status and containers of all apps),
// "app:<id>" (one app, with the resource usage of its containers).
const listeners = new Map() // topic -> Set of callbacks
const latest = new Map() // topic -> last value on the current connection
let connection = null
let connectedTopics = ''
let timer = null

const connect = () => {
  const topics = document.hidden ? '' : [...listeners.keys()].sort().join(',')
  if (topics === connectedTopics) return

  connection?.close()
  connection = null
  connectedTopics = topics
  latest.clear()
  if (!topics) return
  connection = useNuxtApp().$sseConnect(`/stream?topics=${encodeURIComponent(topics)}`, (message) => {
    const { topic, data } = JSON.parse(message)
    latest.set(topic, data)
    listeners.get(topic)?.forEach(callback => callback(data))
  })
}

// Waits a moment, so that going to another page changes the connection once
const update = (nuxtApp) => {
  clearTimeout(timer)
  timer = setTimeout(() => nuxtApp.runWithContext(connect), 100)
}

let watchesVisibility = false

// Calls callback with the topic's value, at first and after every change, while the calling
// component is shown.
export const useLive = (topic, callback) => {
  const nuxtApp = useNuxtApp()
  onMounted(() => {
    if (!watchesVisibility) {
      watchesVisibility = true
      document.addEventListener('visibilitychange', () => update(nuxtApp))
    }
    if (!listeners.has(topic)) listeners.set(topic, new Set())
    listeners.get(topic).add(callback)
    if (latest.has(topic)) callback(latest.get(topic))
    update(nuxtApp)
  })
  onBeforeUnmount(() => {
    const callbacks = listeners.get(topic)
    callbacks?.delete(callback)
    if (!callbacks?.size) listeners.delete(topic)
    update(nuxtApp)
  })
}
