import { useEffect, useState, type ReactNode } from 'react'
import { NavLink, Outlet } from 'react-router-dom'
import {
  Activity,
  BookOpen,
  FlaskConical,
  History,
  RadioTower,
  Settings2,
  ShieldCheck,
  WifiOff,
} from 'lucide-react'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { TimeDisplayToggle } from '@/lib/timezone'
import type { Health } from '@/lib/types'

const APP_VERSION = '1.2.0'

const navigation = [
  { to: '/', label: 'Live', longLabel: 'Live signals', icon: Activity, end: true },
  { to: '/signals', label: 'History', longLabel: 'Signal history', icon: History },
  { to: '/backtests', label: 'Backtest', longLabel: 'Backtests', icon: FlaskConical },
  { to: '/settings', label: 'Settings', longLabel: 'Settings', icon: Settings2 },
  { to: '/docs', label: 'Docs', longLabel: 'Docs', icon: BookOpen },
]

function Brand({ compact = false }: { compact?: boolean }) {
  return (
    <div className="flex min-w-0 items-center gap-2.5 sm:gap-3">
      <div className="relative flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-gradient-to-br from-accent-400 to-accent-600 text-base-950 shadow-[0_0_24px_rgba(20,207,152,0.35)] sm:h-9 sm:w-9">
        <Activity className="h-4 w-4 sm:h-5 sm:w-5" strokeWidth={2.5} />
      </div>
      <div className="min-w-0 leading-tight">
        <div className="truncate text-sm font-bold tracking-tight text-white">Signal</div>
        {!compact && (
          <div className="truncate text-[10px] font-medium uppercase tracking-[0.14em] text-slate-500">HARSI × CT Volume</div>
        )}
      </div>
    </div>
  )
}

function HealthPill({ health, offline }: { health: Health | null; offline: boolean }) {
  const healthy = !offline && health?.database === 'up'
  return (
    <div
      className={cn(
        'inline-flex shrink-0 items-center gap-1.5 rounded-full border px-2 py-1 text-[10px] font-semibold uppercase tracking-[0.06em] sm:gap-2 sm:px-2.5 sm:tracking-[0.08em]',
        healthy
          ? 'border-accent-500/25 bg-accent-500/10 text-accent-400'
          : 'border-warn/25 bg-warn/10 text-warn',
      )}
      title={health ? `API v${health.version} · database ${health.database}` : 'API unreachable'}
    >
      {healthy ? <ShieldCheck className="h-3 w-3 shrink-0" /> : <WifiOff className="h-3 w-3 shrink-0" />}
      <span className="truncate">{healthy ? `API v${health?.version ?? '—'}` : offline ? 'Offline' : 'Degraded'}</span>
    </div>
  )
}

function NavItems({ mobile = false }: { mobile?: boolean }) {
  return (
    <>
      {navigation.map((item) => {
        const Icon = item.icon
        return (
          <NavLink
            key={item.to}
            to={item.to}
            end={item.end}
            className={({ isActive }) =>
              cn(
                'group flex items-center gap-2.5 rounded-xl text-sm font-medium transition focus:outline-none focus-visible:ring-2 focus-visible:ring-accent-500/50',
                mobile
                  ? 'min-w-0 flex-1 flex-col justify-center gap-1 px-1 py-2 text-[10px] leading-none'
                  : 'px-3 py-2',
                isActive
                  ? 'bg-accent-500/10 text-accent-400'
                  : 'text-slate-400 hover:bg-white/[0.04] hover:text-slate-200',
              )
            }
          >
            <Icon className={cn('h-4 w-4 shrink-0', mobile && 'h-[19px] w-[19px]')} />
            <span className="truncate">{mobile ? item.label : item.longLabel}</span>
          </NavLink>
        )
      })}
    </>
  )
}

function Sidebar({ health, offline }: { health: Health | null; offline: boolean }) {
  return (
    <aside className="fixed inset-y-0 left-0 z-30 hidden w-60 flex-col border-r border-white/[0.06] bg-base-950/70 px-4 py-5 backdrop-blur-xl md:flex">
      <Brand />
      <nav className="mt-8 flex flex-1 flex-col gap-1">
        <div className="mb-2 px-3 text-[10px] font-semibold uppercase tracking-[0.14em] text-slate-600">Workspace</div>
        <NavItems />
        <div className="mt-auto space-y-3 pt-6">
          <div className="rounded-xl border border-white/[0.06] bg-white/[0.02] p-3">
            <div className="flex items-center gap-2 text-[11px] font-semibold text-slate-400">
              <RadioTower className="h-3.5 w-3.5 text-accent-400" />
              Streaming
            </div>
            <p className="mt-1 text-[11px] leading-relaxed text-slate-500">
              Binance, Bybit and OKX · 1m / 5m / 15m closed-candle evaluation.
            </p>
          </div>
          <TimeDisplayToggle />
          <HealthPill health={health} offline={offline} />
          <p className="text-[10px] text-slate-600">Signal Platform · v{APP_VERSION}</p>
        </div>
      </nav>
    </aside>
  )
}

function MobileNav() {
  return (
    <nav
      aria-label="Primary"
      className="fixed inset-x-0 bottom-0 z-40 border-t border-white/[0.08] bg-base-950/95 pb-[env(safe-area-inset-bottom)] backdrop-blur-xl md:hidden"
    >
      <div className="flex items-stretch justify-around px-1">
        <NavItems mobile />
      </div>
    </nav>
  )
}

export function Layout() {
  const [health, setHealth] = useState<Health | null>(null)
  const [offline, setOffline] = useState(false)

  useEffect(() => {
    let active = true
    const load = () => {
      api
        .health()
        .then((value) => {
          if (!active) return
          setHealth(value)
          setOffline(false)
        })
        .catch(() => {
          if (active) setOffline(true)
        })
    }
    load()
    const id = window.setInterval(load, 15000)
    return () => {
      active = false
      window.clearInterval(id)
    }
  }, [])

  return (
    <div className="min-h-screen overflow-x-hidden">
      <Sidebar health={health} offline={offline} />
      <div className="min-w-0 pb-[calc(4.75rem+env(safe-area-inset-bottom))] md:pb-0 md:pl-60">
        <header className="sticky top-0 z-30 flex items-center justify-between gap-2 border-b border-white/[0.06] bg-base-950/90 px-3 py-2.5 backdrop-blur-xl sm:px-4 md:hidden">
          <Brand compact />
          <div className="flex min-w-0 items-center gap-1.5">
            <TimeDisplayToggle />
            <HealthPill health={health} offline={offline} />
          </div>
        </header>
        <main className="mx-auto w-full max-w-[1500px] px-3 py-5 sm:px-6 sm:py-6 lg:px-8">
          <PageShell>
            <Outlet />
          </PageShell>
        </main>
        <footer className="mx-auto flex w-full max-w-[1500px] flex-wrap items-center justify-between gap-2 px-3 pb-6 text-[11px] text-slate-600 sm:px-6 md:pb-8 lg:px-8">
          <span>Signal Platform v{APP_VERSION} · deterministic closed-candle engine</span>
          <a href="/api/v1/openapi.yaml" className="transition hover:text-slate-300" target="_blank" rel="noreferrer">
            OpenAPI spec
          </a>
        </footer>
      </div>
      <MobileNav />
    </div>
  )
}

function PageShell({ children }: { children: ReactNode }) {
  return <div className="min-w-0 space-y-5 sm:space-y-6">{children}</div>
}
