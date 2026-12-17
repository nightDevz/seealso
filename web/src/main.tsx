import { createRoot } from 'react-dom/client'
import { App } from './App'
import './styles.css'
import { watchSystemTheme } from './theme'

watchSystemTheme()

createRoot(document.getElementById('root')!).render(<App />)
