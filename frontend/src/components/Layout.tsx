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
import type { Health } from '@/lib/types'

const navigation = [
  { to: '/', label: 'Live signals', icon: Activity, end: true },
  { to: '/signals', label: 'Signal history', icon: History },
  { to: '/backtests', label: 'Backtests', icon: FlaskConical },
  { to: '/settings', label: 'Settings', icon: Settings2 },
  { to: '/docs', label: 'Docs', icon: BookOpen },
]

function Brand() {
  return (
    <div className="flex items-center gap-3">
      <div className="relative flex h-9 w-9 items-center justify-center rounded-xl bg-gradient-to-br from-accent-400 to-accent-600 text-base-950 shadow-[0_0_24px_rgba(20,207,152,0.35)]">
        <Activity className="h-5 w-5" strokeWidth={2.5} />
      </div>
      <div className="leading-tight">
        <div className="text-sm font-bold tracking-tight text-white">Signal</div>
        <div className="text-[10px] font-medium uppercase tracking-[0.14em] text-slate-500">HARSI × CT Volume</div>
      </div>
    </div>
  )
}

function HealthPill({ health, offline }: { health: Health | null; offline: boolean }) {
  const healthy = !offline && health?.database === 'up'
  return (
    <div
      className={cn(
        'inline-flex items-center gap-2 rounded-full border px-2.5 py-1 text-[10px] font-semibold uppercase tracking-[0.08em]',
        healthy
          ? 'border-accent-500/25 bg-accent-500/10 text-accent-400'
          : 'border-warn/25 bg-warn/10 text-warn',
      )}
      title={health ? `API v${health.version} · database ${health.database}` : 'API unreachable'}
    >
      {healthy ? <ShieldCheck className="h-3 w-3" /> : <WifiOff className="h-3 w-3" />}
      {healthy ? `API v${health?.version ?? '—'}` : offline ? 'API offline' : 'degraded'}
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
                'group flex items-center gap-2.5 rounded-xl px-3 py-2 text-sm font-medium transition',
                mobile && 'shrink-0 flex-col gap-1 px-3 py-1.5 text-[10px]',
                isActive
                  ? 'bg-accent-500/10 text-accent-400'
                  : 'text-slate-400 hover:bg-white/[0.04] hover:text-slate-200',
              )
            }
          >
            <Icon className={cn('h-4 w-4', mobile && 'h-[18px] w-[18px]')} />
            <span>{item.label}</span>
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
          <HealthPill health={health} offline={offline} />
          <p className="text-[10px] text-slate-600">Signal Platform · v1.0.0</p>
        </div>
      </nav>
    </aside>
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
    <div className="min-h-screen">
      <Sidebar health={health} offline={offline} />
      <div className="md:pl-60">
        <header className="sticky top-0 z-20 flex items-center justify-between gap-3 border-b border-white/[0.06] bg-base-950/80 px-4 py-3 backdrop-blur-xl md:hidden">
          <Brand />
          <HealthPill health={health} offline={offline} />
        </header>
        <nav className="sticky top-[57px] z-20 flex items-center gap-1 overflow-x-auto border-b border-white/[0.06] bg-base-950/85 px-2 py-1.5 backdrop-blur-xl md:hidden">
          <NavItems mobile />
        </nav>
        <main className="mx-auto w-full max-w-[1500px] px-4 py-6 sm:px-6 lg:px-8">
          <PageShell>
            <Outlet />
          </PageShell>
        </main>
        <footer className="mx-auto flex w-full max-w-[1500px] flex-wrap items-center justify-between gap-2 px-4 pb-8 text-[11px] text-slate-600 sm:px-6 lg:px-8">
          <span>Signal Platform v1.0.0 · deterministic closed-candle engine</span>
          <a href="/api/v1/openapi.yaml" className="transition hover:text-slate-300" target="_blank" rel="noreferrer">
            OpenAPI spec
          </a>
        </footer>
      </div>
    </div>
  )
}

function PageShell({ children }: { children: ReactNode }) {
  return <div className="space-y-6">{children}</div>
}
