import type { ReactNode } from 'react'

import { cn } from '@/lib/utils'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

interface FormSectionProps {
  title: string
  description?: string
  className?: string
  children: ReactNode
}

/**
 * Grouped block for long forms. Keeps related fields together and gives the
 * reader a heading to scan, instead of one flat wall of inputs.
 */
export function FormSection({
  title,
  description,
  className,
  children,
}: FormSectionProps) {
  return (
    <section className={cn('space-y-3', className)}>
      <div className="flex items-center gap-3">
        <h3 className="text-sm font-semibold tracking-tight">{title}</h3>
        <div className="bg-border h-px flex-1" />
      </div>
      {description && (
        <p className="text-muted-foreground -mt-1 text-xs">{description}</p>
      )}
      {children}
    </section>
  )
}

interface FormFieldProps {
  label: string
  htmlFor?: string
  required?: boolean
  description?: string
  className?: string
  children: ReactNode
}

export function FormField({
  label,
  htmlFor,
  required,
  description,
  className,
  children,
}: FormFieldProps) {
  return (
    <div className={cn('space-y-1.5', className)}>
      <Label htmlFor={htmlFor} className="text-sm">
        {label}
        {required && <span className="text-destructive"> *</span>}
      </Label>
      {children}
      {description && (
        <p className="text-muted-foreground text-xs leading-relaxed">
          {description}
        </p>
      )}
    </div>
  )
}

interface FormToggleRowProps {
  id: string
  label: string
  description?: string
  checked: boolean
  onCheckedChange: (checked: boolean) => void
  disabled?: boolean
}

export function FormToggleRow({
  id,
  label,
  description,
  checked,
  onCheckedChange,
  disabled,
}: FormToggleRowProps) {
  return (
    <div className="flex items-start justify-between gap-4 rounded-lg border px-3 py-2.5">
      <div className="min-w-0">
        <Label htmlFor={id} className="text-sm font-medium">
          {label}
        </Label>
        {description && (
          <p className="text-muted-foreground mt-0.5 text-xs leading-relaxed">
            {description}
          </p>
        )}
      </div>
      <Switch
        id={id}
        checked={checked}
        onCheckedChange={onCheckedChange}
        disabled={disabled}
      />
    </div>
  )
}
