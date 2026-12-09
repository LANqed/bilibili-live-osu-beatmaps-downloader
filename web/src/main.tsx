import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { CssBaseline, ThemeProvider } from '@mui/material'
import { md2Theme } from './theme'
import App from './App'
import Overlay from './Overlay'

const isOverlayRoute = window.location.pathname.replace(/\/+$/, '') === '/overlay'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    {isOverlayRoute ? (
      <Overlay />
    ) : (
      <ThemeProvider theme={md2Theme}>
        <CssBaseline />
        <App />
      </ThemeProvider>
    )}
  </StrictMode>,
)
