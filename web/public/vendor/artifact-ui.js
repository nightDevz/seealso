// A small stand-in for shadcn/ui, for React artifacts as Claude makes them:
// they import "@/components/ui/card" and the like, which claude.ai provides.
// The same names here, drawn with Tailwind classes, so such an artifact runs.
// Loaded in the sandboxed artifact frame; "react" comes from its import map.
import React from 'react'

const h = React.createElement
const { createContext, useContext, useState, useEffect, forwardRef } = React

export function cn(...parts) {
  return parts
    .flat(Infinity)
    .flatMap(p => (p && typeof p === 'object' ? Object.keys(p).filter(k => p[k]) : [p]))
    .filter(Boolean)
    .join(' ')
}

const el = (tag, base, name) => {
  const C = forwardRef(({ className, ...props }, ref) => h(tag, { ref, className: cn(base, className), ...props }))
  C.displayName = name
  return C
}

// Card
export const Card = el('div', 'rounded-lg border bg-white text-gray-950 shadow-sm', 'Card')
export const CardHeader = el('div', 'flex flex-col space-y-1.5 p-6', 'CardHeader')
export const CardTitle = el('h3', 'text-2xl font-semibold leading-none tracking-tight', 'CardTitle')
export const CardDescription = el('p', 'text-sm text-gray-500', 'CardDescription')
export const CardContent = el('div', 'p-6 pt-0', 'CardContent')
export const CardFooter = el('div', 'flex items-center p-6 pt-0', 'CardFooter')

// Button
const buttonVariants = {
  default: 'bg-gray-900 text-white hover:bg-gray-800',
  destructive: 'bg-red-600 text-white hover:bg-red-700',
  outline: 'border border-gray-300 bg-white hover:bg-gray-100',
  secondary: 'bg-gray-100 text-gray-900 hover:bg-gray-200',
  ghost: 'hover:bg-gray-100',
  link: 'text-gray-900 underline-offset-4 hover:underline',
}
const buttonSizes = { default: 'h-10 px-4 py-2', sm: 'h-9 rounded-md px-3', lg: 'h-11 rounded-md px-8', icon: 'h-10 w-10' }
export const Button = forwardRef(({ className, variant = 'default', size = 'default', asChild, ...props }, ref) =>
  h('button', {
    ref,
    className: cn(
      'inline-flex items-center justify-center gap-2 whitespace-nowrap rounded-md text-sm font-medium transition-colors disabled:pointer-events-none disabled:opacity-50',
      buttonVariants[variant] ?? buttonVariants.default,
      buttonSizes[size] ?? buttonSizes.default,
      className,
    ),
    ...props,
  }),
)
Button.displayName = 'Button'

// Form fields
export const Input = el('input', 'flex h-10 w-full rounded-md border border-gray-300 bg-white px-3 py-2 text-sm placeholder:text-gray-400 focus:outline-none focus:ring-2 focus:ring-gray-400 disabled:opacity-50', 'Input')
export const Textarea = el('textarea', 'flex min-h-[80px] w-full rounded-md border border-gray-300 bg-white px-3 py-2 text-sm placeholder:text-gray-400 focus:outline-none focus:ring-2 focus:ring-gray-400', 'Textarea')
export const Label = el('label', 'text-sm font-medium leading-none', 'Label')
export const Separator = forwardRef(({ className, orientation = 'horizontal', ...props }, ref) =>
  h('div', { ref, role: 'separator', className: cn('shrink-0 bg-gray-200', orientation === 'horizontal' ? 'h-px w-full' : 'h-full w-px', className), ...props }),
)

export function Checkbox({ checked, onCheckedChange, className, ...props }) {
  return h('input', { type: 'checkbox', checked: !!checked, onChange: e => onCheckedChange?.(e.target.checked), className: cn('h-4 w-4 rounded border-gray-300', className), ...props })
}
export function Switch({ checked, onCheckedChange, className, ...props }) {
  return h(
    'button',
    { type: 'button', role: 'switch', 'aria-checked': !!checked, onClick: () => onCheckedChange?.(!checked), className: cn('relative inline-flex h-6 w-11 items-center rounded-full transition-colors', checked ? 'bg-gray-900' : 'bg-gray-300', className), ...props },
    h('span', { className: cn('inline-block h-5 w-5 rounded-full bg-white shadow transition-transform', checked ? 'translate-x-5' : 'translate-x-0.5') }),
  )
}
export function Slider({ value = [0], onValueChange, min = 0, max = 100, step = 1, className, ...props }) {
  return h('input', { type: 'range', min, max, step, value: value[0], onChange: e => onValueChange?.([Number(e.target.value)]), className: cn('w-full', className), ...props })
}
export function Progress({ value = 0, className, ...props }) {
  return h('div', { className: cn('relative h-4 w-full overflow-hidden rounded-full bg-gray-200', className), ...props }, h('div', { className: 'h-full bg-gray-900 transition-all', style: { width: `${value}%` } }))
}

// Badge, Alert
const badgeVariants = { default: 'bg-gray-900 text-white', secondary: 'bg-gray-100 text-gray-900', destructive: 'bg-red-600 text-white', outline: 'border border-gray-300 text-gray-900' }
export function Badge({ className, variant = 'default', ...props }) {
  return h('div', { className: cn('inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-semibold', badgeVariants[variant] ?? badgeVariants.default, className), ...props })
}
export const Alert = forwardRef(({ className, variant, ...props }, ref) =>
  h('div', { ref, role: 'alert', className: cn('relative w-full rounded-lg border p-4', variant === 'destructive' ? 'border-red-300 text-red-700' : 'border-gray-200', className), ...props }),
)
export const AlertTitle = el('h5', 'mb-1 font-medium leading-none tracking-tight', 'AlertTitle')
export const AlertDescription = el('div', 'text-sm', 'AlertDescription')

// Avatar
export const Avatar = el('span', 'relative flex h-10 w-10 shrink-0 overflow-hidden rounded-full', 'Avatar')
export function AvatarImage({ className, ...props }) {
  return h('img', { className: cn('aspect-square h-full w-full', className), ...props })
}
export const AvatarFallback = el('span', 'flex h-full w-full items-center justify-center rounded-full bg-gray-100', 'AvatarFallback')

// Tabs
const TabsContext = createContext(null)
export function Tabs({ defaultValue, value, onValueChange, className, children, ...props }) {
  const [own, setOwn] = useState(defaultValue)
  const current = value ?? own
  const set = v => {
    setOwn(v)
    onValueChange?.(v)
  }
  return h(TabsContext.Provider, { value: { current, set } }, h('div', { className, ...props }, children))
}
export const TabsList = el('div', 'inline-flex h-10 items-center justify-center rounded-md bg-gray-100 p-1 text-gray-500', 'TabsList')
export function TabsTrigger({ value, className, ...props }) {
  const t = useContext(TabsContext)
  const on = t?.current === value
  return h('button', { type: 'button', role: 'tab', 'aria-selected': on, onClick: () => t?.set(value), className: cn('inline-flex items-center justify-center rounded-sm px-3 py-1.5 text-sm font-medium', on && 'bg-white text-gray-950 shadow-sm', className), ...props })
}
export function TabsContent({ value, className, ...props }) {
  const t = useContext(TabsContext)
  return t?.current === value ? h('div', { role: 'tabpanel', className: cn('mt-2', className), ...props }) : null
}

// Select: a list that opens under its trigger.
const SelectContext = createContext(null)
export function Select({ value, defaultValue, onValueChange, children }) {
  const [own, setOwn] = useState(defaultValue)
  const [open, setOpen] = useState(false)
  const [labels] = useState(() => new Map())
  const current = value ?? own
  const choose = v => {
    setOwn(v)
    onValueChange?.(v)
    setOpen(false)
  }
  return h(SelectContext.Provider, { value: { current, choose, open, setOpen, labels } }, h('div', { className: 'relative' }, children))
}
export function SelectTrigger({ className, children, ...props }) {
  const s = useContext(SelectContext)
  return h('button', { type: 'button', onClick: () => s.setOpen(!s.open), className: cn('flex h-10 w-full items-center justify-between rounded-md border border-gray-300 bg-white px-3 py-2 text-sm', className), ...props }, children, h('span', { 'aria-hidden': true }, '▾'))
}
export function SelectValue({ placeholder }) {
  const s = useContext(SelectContext)
  return h('span', null, s.current === undefined ? placeholder : (s.labels.get(s.current) ?? s.current))
}
export function SelectContent({ className, children }) {
  const s = useContext(SelectContext)
  return h('div', { role: 'listbox', className: cn('absolute z-50 mt-1 w-full rounded-md border bg-white py-1 shadow-md', !s.open && 'hidden', className) }, children)
}
export function SelectItem({ value, className, children }) {
  const s = useContext(SelectContext)
  s.labels.set(value, typeof children === 'string' ? children : value)
  return h('div', { role: 'option', 'aria-selected': s.current === value, onClick: () => s.choose(value), className: cn('cursor-pointer px-3 py-1.5 text-sm hover:bg-gray-100', s.current === value && 'font-semibold', className) }, children)
}

// Dialog
const DialogContext = createContext(null)
export function Dialog({ open, defaultOpen, onOpenChange, children }) {
  const [own, setOwn] = useState(!!defaultOpen)
  const shown = open ?? own
  const set = v => {
    setOwn(v)
    onOpenChange?.(v)
  }
  return h(DialogContext.Provider, { value: { shown, set } }, children)
}
export function DialogTrigger({ children, asChild }) {
  const d = useContext(DialogContext)
  if (asChild && React.isValidElement(children)) return React.cloneElement(children, { onClick: () => d.set(true) })
  return h('button', { type: 'button', onClick: () => d.set(true) }, children)
}
export function DialogContent({ className, children }) {
  const d = useContext(DialogContext)
  useEffect(() => {
    if (!d.shown) return
    const key = e => e.key === 'Escape' && d.set(false)
    addEventListener('keydown', key)
    return () => removeEventListener('keydown', key)
  }, [d.shown])
  if (!d.shown) return null
  return h(
    'div',
    { className: 'fixed inset-0 z-50 flex items-center justify-center bg-black/50', onClick: () => d.set(false) },
    h('div', { role: 'dialog', className: cn('relative w-full max-w-lg rounded-lg bg-white p-6 shadow-lg', className), onClick: e => e.stopPropagation() }, children),
  )
}
export const DialogHeader = el('div', 'flex flex-col space-y-1.5 mb-4', 'DialogHeader')
export const DialogTitle = el('h2', 'text-lg font-semibold', 'DialogTitle')
export const DialogDescription = el('p', 'text-sm text-gray-500', 'DialogDescription')
export const DialogFooter = el('div', 'mt-4 flex justify-end gap-2', 'DialogFooter')
