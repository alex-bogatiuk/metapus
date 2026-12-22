"use client"

import { useState } from "react"
import { Check, ChevronsUpDown } from "lucide-react"
import { timezones } from "@/lib/timezones"
import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command"

interface TimezonePickerProps {
  id?: string
  value: string
  onChange: (timezone: string) => void
  "aria-label"?: string
  "aria-invalid"?: boolean
}

/** Picks an IANA timezone from a searchable list. */
export function TimezonePicker({ id, value, onChange, "aria-label": label, "aria-invalid": invalid }: TimezonePickerProps) {
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState("")
  const query = search.trim().toLowerCase()

  return (
    <Popover open={open} onOpenChange={next => { setOpen(next); if (next) setSearch("") }}>
      <PopoverTrigger asChild>
        <Button type="button" id={id} variant="outline" role="combobox" aria-expanded={open}
          aria-label={label && `${label}: ${value || "не выбран"}`} aria-invalid={invalid} className="w-full justify-between">
          <span className="truncate">{value || "Выберите часовой пояс"}</span>
          <ChevronsUpDown data-icon="inline-end" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" collisionPadding={8} className="w-80 max-w-[calc(100vw-2rem)] p-0">
        <Command shouldFilter={false}>
          <CommandInput placeholder="Поиск часового пояса…" aria-label="Поиск часового пояса" value={search} onValueChange={setSearch} />
          <CommandList>
            <CommandEmpty>Часовой пояс не найден</CommandEmpty>
            <CommandGroup>
              {timezones(value).filter(zone => zone.toLowerCase().includes(query)).map(zone => (
                <CommandItem key={zone} value={zone} onSelect={() => { onChange(zone); setOpen(false) }}>
                  {zone === value && <Check data-icon="inline-start" />}
                  {zone}
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  )
}
