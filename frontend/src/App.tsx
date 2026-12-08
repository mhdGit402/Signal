import { Navigate, Route, Routes } from 'react-router-dom'
import { Layout } from '@/components/Layout'
import { BacktestPage } from '@/pages/BacktestPage'
import { DocsPage } from '@/pages/DocsPage'
import { LivePage } from '@/pages/LivePage'
import { SettingsPage } from '@/pages/SettingsPage'
import { SignalDetailPage } from '@/pages/SignalDetailPage'
import { SignalsPage } from '@/pages/SignalsPage'

export function App() {
  return (
    <Routes>
      <Route element={<Layout />}>
        <Route index element={<LivePage />} />
        <Route path="/signals" element={<SignalsPage />} />
        <Route path="/signals/:id" element={<SignalDetailPage />} />
        <Route path="/backtests" element={<BacktestPage />} />
        <Route path="/settings" element={<SettingsPage />} />
        <Route path="/docs" element={<DocsPage />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  )
}
