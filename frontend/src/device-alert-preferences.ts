export const deviceAlertKey = 'portfolio.device-alerts.v1'

export const deviceAlertLabels = {
  reminders: 'Profile reminders',
  projects: 'Project alerts',
  countdown: 'Countdown alerts',
}

export type DeviceAlertKind = keyof typeof deviceAlertLabels
export type DeviceAlertPreferences = Record<DeviceAlertKind, boolean> & {sound: boolean}
export const defaultDeviceAlerts: DeviceAlertPreferences = {reminders: true, projects: true, countdown: true, sound: false}
type BrowserStorage = Pick<Storage, 'getItem' | 'setItem'>

export function readDeviceAlerts(storage: BrowserStorage): DeviceAlertPreferences {
  const raw = storage.getItem(deviceAlertKey)
  if (raw === null) return {...defaultDeviceAlerts}
  if (raw.length > 256) throw new Error('Invalid device alert preferences')
  const value = JSON.parse(raw)
  if (!value || value.version !== 1 || typeof value.reminders !== 'boolean' ||
      typeof value.projects !== 'boolean' || typeof value.countdown !== 'boolean' ||
      (value.sound !== undefined && typeof value.sound !== 'boolean')) {
    throw new Error('Invalid device alert preferences')
  }
  return {reminders: value.reminders, projects: value.projects, countdown: value.countdown, sound: value.sound ?? false}
}

export function writeDeviceAlerts(storage: BrowserStorage, preferences: DeviceAlertPreferences) {
  const {reminders, projects, countdown, sound} = preferences
  storage.setItem(deviceAlertKey, JSON.stringify({version: 1, reminders, projects, countdown, sound}))
}

export function visibleDeviceAlerts<T extends {source: string}>(alerts: T[], preferences: DeviceAlertPreferences) {
  return alerts.filter(alert => {
    if (alert.source === 'profile') return preferences.reminders
    if (alert.source === 'timer') return preferences.countdown
    return preferences.projects
  })
}
