// Translates between the schedules that the form offers and their cron fields
export const weekdays = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']

const isNumber = (field) => /^\d+$/.test(field)
const pad = (n) => String(n).padStart(2, '0')

// Schedules that the form cannot express are "custom"
export const parseCron = (cron) => {
  const result = { frequency: 'custom', cron, time: '03:00', weekday: 0, day: 1 }
  const fields = cron.trim().split(/\s+/)
  const [minute, hour, day, month, weekday] = fields
  if (fields.length !== 5 || !isNumber(minute) || month !== '*') return result

  if (hour === '*') {
    return day === '*' && weekday === '*' && minute === '0' ? { ...result, frequency: 'hourly' } : result
  }
  if (!isNumber(hour)) return result
  result.time = `${pad(hour)}:${pad(minute)}`
  if (day === '*' && weekday === '*') return { ...result, frequency: 'daily' }
  if (day === '*' && /^[0-6]$/.test(weekday)) return { ...result, frequency: 'weekly', weekday: Number(weekday) }
  if (isNumber(day) && day <= 28 && weekday === '*') return { ...result, frequency: 'monthly', day: Number(day) }
  return result
}

export const buildCron = ({ frequency, cron, time, weekday, day }) => {
  const [hour, minute] = time.split(':').map(Number)
  switch (frequency) {
    case 'hourly': return '0 * * * *'
    case 'daily': return `${minute} ${hour} * * *`
    case 'weekly': return `${minute} ${hour} * * ${weekday}`
    case 'monthly': return `${minute} ${hour} ${day} * *`
    default: return cron.trim()
  }
}

export const describeCron = (cron) => {
  const { frequency, time, weekday, day } = parseCron(cron)
  switch (frequency) {
    case 'hourly': return 'Every hour'
    case 'daily': return `Every day at ${time} (server time)`
    case 'weekly': return `Every ${weekdays[weekday]} at ${time} (server time)`
    case 'monthly': return `On day ${day} of every month at ${time} (server time)`
    default: return `Schedule ${cron}`
  }
}
