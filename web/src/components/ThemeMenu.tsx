// Light, dark, or the computer's setting.
import { useState } from 'react'
import { Check, Monitor, Moon, Sun } from 'lucide-react'
import { setThemeChoice, themeChoice, type ThemeChoice } from '../theme'
import { Menu } from './ui'

const choices: { value: ThemeChoice; label: string; icon: typeof Sun }[] = [
  { value: 'system', label: 'Same as the computer', icon: Monitor },
  { value: 'light', label: 'Light', icon: Sun },
  { value: 'dark', label: 'Dark', icon: Moon },
]

export function ThemeMenu() {
  const [choice, setChoice] = useState(themeChoice)
  const Current = choices.find(c => c.value === choice)!.icon
  return (
    <Menu
      label={`Appearance: ${choices.find(c => c.value === choice)!.label}`}
      trigger={<Current size={18} />}
      items={choices.map(c => ({
        label: c.label,
        icon: c.value === choice ? <Check size={15} /> : <c.icon size={15} />,
        onSelect: () => {
          setThemeChoice(c.value)
          setChoice(c.value)
        },
      }))}
    />
  )
}
