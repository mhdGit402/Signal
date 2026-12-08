import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react'
import { Clock } from 'lucide-react'
import { getTimeDisplayMode, setTimeDisplayMode, type TimeDisplayMode } from './format'
import { cn } from './cn'

const STORAGE_KEY = 'signal.timeDisplayMode'

function storedMode(): TimeDisplayMode {
  if (typeof window === 'undefined') return 'local'
  try {
    return window.localStorage.getItem(STORAGE_KEY) === 'utc' ? 'utc' : 'local'
  } catch {
    return 'local'
  }
}

// Apply the persisted preference before the first render so timestamps are
// never briefly shown in the wrong zone.
setTimeDisplayMode(storedMode())

interface TimezoneContextValue {
  mode: TimeDisplayMode
  label: string
  setMode: (mode: TimeDisplayMode) => void
  toggle: () => void
}

const TimezoneContext = createContext<TimezoneContextValue | null>(null)

export function TimezoneProvider({ children }: { children: ReactNode }) {
  const [mode, setModeState] = useState<TimeDisplayMode>(() => getTimeDisplayMode())

  const setMode = useCallback((next: TimeDisplayMode) => {
    setDisplayTimeMode(next)
    setModeState(next)
  }, [])

  const toggle = useCallback(() => {
    setModeState((current) => {
      const next: TimeDisplayMode = current === 'utc' ? 'local' : 'utc'
      setDisplayTimeMode(next)
      return next
    })
  }, [])

  const value = useMemo<TimezoneContextValue>(
    () => ({ mode, label: mode === 'utc' ? 'UTC' : 'Local', setMode, toggle }),
    [mode, setMode, toggle],
  )

  return <TimezoneContext.Provider value={value}>{children}</TimezoneContext.Provider>
}

function setDisplayTimeMode(mode: TimeDisplayMode) {
  setTimeDisplayMode(mode)
  if (typeof window === 'undefined') return
  try {
    window.localStorage.setItem(STORAGE_KEY, mode)
  } catch {
    // Storage may be unavailable (private mode); the in-memory setting still works.
  }
}

export function useTimezone(): TimezoneContextValue {
  const value = useContext(TimezoneContext)
  if (!value) throw new Error('useTimezone must be used inside <TimezoneProvider>')
  return value
}

export function TimeDisplayToggle({ className }: { className?: string }) {
  const { mode, label, toggle } = useTimezone()
  return (
    <button
      type="button"
      onClick={toggle}
      aria-label={`Time display: ${label}. Switch to ${mode === 'utc' ? 'local time' : 'UTC'}.`}
      title={`Times shown in ${mode === 'utc' ? 'UTC' : 'your device time zone'}`}
      className={cn(
        'inline-flex items-center gap-1.5 rounded-full border border-white/[0.08] bg-white/[0.03] px-2.5 py-1 text-[10px] font-semibold uppercase tracking-[0.08em] text-slate-400 transition hover:border-accent-500/30 hover:text-accent-300 focus:outline-none focus-visible:ring-2 focus-visible:ring-accent-500/50',
        className,
      )}
    >
      <Clock className="h-3 w-3" />
      {label}
    </button>
  )
}
