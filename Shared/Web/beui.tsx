/*! beUI — https://beui.dev
MIT License

Copyright (c) 2026 Saurabh Chauhan

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/

// Adapted from beUI's registry sources: components/motion/button/base,
// components/motion/alert, components/motion/animated-badge and lib/ease.
// Local CSS replaces Tailwind. Unused sound, ripple and i18n slots are omitted.
// Use normal presence transitions: popLayout injects styles blocked by our CSP.
import { AlertCircle, CheckCircle2, Info, TriangleAlert } from 'lucide-react'
import { AnimatePresence, motion, useReducedMotion, type HTMLMotionProps } from 'motion/react'
import { forwardRef, type ReactNode } from 'react'

const EASE_OUT = [0.16, 1, 0.3, 1] as const
const SPRING_PRESS = { type: 'spring', stiffness: 500, damping: 30, mass: 0.6 } as const
const SPRING_SWAP = { type: 'spring', stiffness: 460, damping: 30, mass: 0.55 } as const

export type ButtonProps = Omit<HTMLMotionProps<'button'>, 'children'> & {
  children: ReactNode
  pressScale?: number
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(
  function Button({ pressScale = 0.97, children, ...rest }, ref) {
    const reduce = useReducedMotion()
    return (
      <motion.button
        ref={ref}
        type="button"
        whileTap={reduce || rest.disabled ? undefined : { scale: pressScale }}
        transition={SPRING_PRESS}
        {...rest}
      >
        {children}
      </motion.button>
    )
  },
)

const VARIANT_ICON = {
  success: CheckCircle2,
  info: Info,
  warning: TriangleAlert,
  destructive: AlertCircle,
}

export function Alert({ variant, children }: {
  variant: keyof typeof VARIANT_ICON
  children: ReactNode
}) {
  const reduce = useReducedMotion()
  const Icon = VARIANT_ICON[variant]
  return (
    <motion.div
      className="message"
      role={variant === 'success' || variant === 'info' ? 'status' : 'alert'}
      data-variant={variant}
      initial={reduce ? false : { opacity: 0, y: -6 }}
      animate={{ opacity: 1, y: 0 }}
      exit={{ opacity: 0, y: reduce ? 0 : -4 }}
      transition={{ duration: reduce ? 0 : 0.18, ease: EASE_OUT }}
    >
      <Icon aria-hidden size={17} />
      <div>{children}</div>
    </motion.div>
  )
}

export type BadgeStatus = 'neutral' | 'info' | 'success' | 'warning'

export function AnimatedBadge({ status, children }: { status: BadgeStatus; children: string }) {
  const reduce = useReducedMotion()
  return (
    <span className="badge" data-status={status}>
      <span className="badge-label">
        <AnimatePresence initial={false}>
          <motion.span
            key={children}
            initial={reduce ? false : { opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            transition={SPRING_SWAP}
            exit={{ opacity: 0, y: reduce ? 0 : -12, transition: { duration: reduce ? 0 : 0.14, ease: EASE_OUT } }}
          >
            {children}
          </motion.span>
        </AnimatePresence>
      </span>
    </span>
  )
}
