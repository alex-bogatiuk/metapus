"use client"

import { fieldToInput } from "@/components/shared/auto-form"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { useSettingsGroupForm } from "@/hooks/useSettingsGroups"
import type { SettingsGroup } from "@/lib/api/settings-groups"

/** The form of a group of settings the configuration declares, by its metadata. */
export function SettingsGroupForm({ group }: { group: SettingsGroup }) {
  const { values, dirty, saving, conflict, change, save, discard } = useSettingsGroupForm(group)
  return (
    <form className="space-y-6" onSubmit={(event) => { event.preventDefault(); void save() }}>
      {conflict && (
        <Alert variant="destructive">
          <AlertTitle>Настройки изменил другой пользователь</AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-3">
            Ваши правки пока на экране, но сохранить их нельзя. Загрузите новые настройки и внесите правки заново.
            <Button type="button" variant="outline" size="sm" onClick={discard}>Загрузить без моих правок</Button>
          </AlertDescription>
        </Alert>
      )}
      <div className="space-y-3">
        {group.fields.map((field) => (
          <div key={field.name} className="grid grid-cols-1 items-center gap-1.5 sm:grid-cols-[minmax(0,1fr)_280px] sm:gap-4">
            <label htmlFor={field.name} className="text-sm font-medium text-foreground">
              {field.label || field.name}
              {field.required && <span className="text-destructive" aria-hidden> *</span>}
            </label>
            {fieldToInput(field, values[field.name], change, saving, false)}
          </div>
        ))}
      </div>
      <div data-material="workspace" className="sticky bottom-0 -mx-6 border-t px-6 py-3">
        <Button type="submit" disabled={!dirty || saving || conflict}>{saving ? "Сохранение…" : "Сохранить"}</Button>
      </div>
    </form>
  )
}
