// SPDX-License-Identifier: Apache-2.0
import {visibleDeviceAlerts,type DeviceAlertPreferences} from './device-alert-preferences.ts'

interface AlertOccurrence {
  source: string
  id: string
  occurrence?: string
  acknowledged?: boolean
}

export function alertSoundTracker(seen: Set<string>) {
  let baseline = false
  return {
    reset() { baseline = false },
    observe<T extends AlertOccurrence>(alerts: T[], preferences: DeviceAlertPreferences, foreground: boolean) {
      const audible = new Set(baseline && foreground && preferences.sound ? visibleDeviceAlerts(alerts, preferences) : [])
      let shouldPlay = false
      for (const alert of alerts) {
        if (!alert.occurrence) continue
        const key = JSON.stringify([alert.source, alert.id, alert.occurrence])
        if (audible.has(alert) && !alert.acknowledged && !seen.has(key)) shouldPlay = true
        seen.add(key)
      }
      baseline = foreground
      return shouldPlay
    },
  }
}

let audio: AudioContext | undefined
let playing: OscillatorNode | undefined

export function alertAudioRunning() { return audio?.state === 'running' }

// Invoke directly from the control's user gesture. Polling never resumes audio.
export async function unlockAlertAudio() {
  if (!audio || audio.state === 'closed') audio = new AudioContext()
  if (audio.state !== 'running') await audio.resume()
  return alertAudioRunning()
}

export function stopAlertAudio() {
  const tone = playing
  playing = undefined
  tone?.stop()
}

export function playAlertAudio() {
  if (!audio || audio.state !== 'running' || playing) return
  const tone = audio.createOscillator()
  const volume = audio.createGain()
  const now = audio.currentTime
  tone.frequency.value = 660
  volume.gain.setValueAtTime(0, now)
  volume.gain.linearRampToValueAtTime(0.045, now + 0.015)
  volume.gain.linearRampToValueAtTime(0, now + 0.15)
  tone.connect(volume).connect(audio.destination)
  tone.onended = () => {
    tone.disconnect()
    volume.disconnect()
    if (playing === tone) playing = undefined
  }
  tone.start(now)
  tone.stop(now + 0.15)
  playing = tone
}
