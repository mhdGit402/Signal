import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import { App } from './App'
import { TimezoneProvider } from './lib/timezone'
import './index.css'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <TimezoneProvider>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </TimezoneProvider>
  </StrictMode>,
)
