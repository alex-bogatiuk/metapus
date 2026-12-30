"use client"

import Link from "next/link"
import { Loader2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Field, FieldContent, FieldDescription, FieldGroup, FieldLabel, FieldLegend, FieldSet } from "@/components/ui/field"
import { Switch } from "@/components/ui/switch"
import { OptionsLoadError } from "@/components/shared/option-create-gate"
import { usePermissions } from "@/hooks/use-permissions"
import { EQUIPMENT_MANAGE, EQUIPMENT_READ } from "@/lib/system-permissions"
import { cn } from "@/lib/utils"
import { useOptionsStore } from "@/stores/useOptionsStore"

const groups = [
  { layer: "platform", title: "Платформа" },
  { layer: "base", title: "Конфигурация" },
  { layer: "addon", title: "Отраслевое решение" },
]

export function FunctionalOptionsSection() {
  const status = useOptionsStore((s) => s.status)
  const options = useOptionsStore((s) => s.options)
  const byKey = useOptionsStore((s) => s.byKey)
  const pendingKey = useOptionsStore((s) => s.pendingKey)
  const setEnabled = useOptionsStore((s) => s.setEnabled)
  const permissions = usePermissions()
  if (status === "error") return <OptionsLoadError />

  return (
    <div className="flex flex-col gap-6">
      {groups.map(({ layer, title }) => {
        const items = options.filter((option) => option.layer === layer)
        if (items.length === 0) return null
        return (
          <FieldSet key={layer}>
            <FieldLegend>{title}</FieldLegend>
            <FieldGroup className="gap-0 divide-y rounded-lg border">
              {items.map((option) => {
                const id = `functional-option-${option.key}`
                const dependencies = option.dependsOn.map((key) => byKey.get(key)?.label ?? key)
                const blocking = option.enabled
                  ? options.find((other) => other.enabled && other.dependsOn.includes(option.key))?.label
                  : option.dependsOn.find((key) => !byKey.get(key)?.enabled)
                const hint = blocking && (option.enabled
                  ? `Сначала выключите «${blocking}»`
                  : `Сначала включите «${byKey.get(blocking)?.label ?? blocking}»`)
                const disabled = pendingKey !== null || !!hint
                const pending = pendingKey === option.key
                return (
                  <Field
                    key={option.key}
                    orientation="horizontal"
                    data-disabled={disabled}
                    className={cn("px-4 py-3", dependencies.length > 0 && "pl-8")}
                  >
                    <FieldContent>
                      <FieldLabel htmlFor={id}>{option.label}</FieldLabel>
                      {dependencies.length > 0 && <FieldDescription>Требует: {dependencies.join(", ")}</FieldDescription>}
                      {hint && <FieldDescription id={`${id}-hint`}>{hint}</FieldDescription>}
                      {option.key === "equipment" && (option.enabled ? permissions.has(EQUIPMENT_READ) : permissions.has(EQUIPMENT_MANAGE)) && (
                        <FieldDescription>
                          <Button variant="link" size="sm" asChild className="h-auto p-0 text-xs">
                            <Link href="/admin/equipment">
                              {option.enabled ? "Открыть «Подключаемое оборудование»" : "Открыть страницу оборудования (просмотр и отзыв установок)"}
                            </Link>
                          </Button>
                        </FieldDescription>
                      )}
                    </FieldContent>
                    {pending && <Loader2 role="status" aria-label="Сохранение" className="size-4 animate-spin" />}
                    <Switch
                      id={id}
                      aria-label={option.label}
                      aria-describedby={hint ? `${id}-hint` : undefined}
                      aria-busy={pending}
                      checked={option.enabled}
                      disabled={disabled}
                      onCheckedChange={(enabled) => void setEnabled(option.key, enabled)}
                    />
                  </Field>
                )
              })}
            </FieldGroup>
          </FieldSet>
        )
      })}
    </div>
  )
}
