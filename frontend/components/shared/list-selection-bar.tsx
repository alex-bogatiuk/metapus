"use client"

import type { LucideIcon } from "lucide-react"
import { X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip"
import { cn } from "@/lib/utils"

const format = (n: number) => n.toLocaleString("ru-RU")

/** A command on list rows. The context menu and the selection bar show the same ones. */
export interface RowCommand {
  key: string
  label: string
  icon: LucideIcon
  /** How many of the rows it changes; null when the server decides by the filter. */
  count: number | null
  disabled?: boolean
  run: () => void
}

/** Toolbar widths, px, from which every command shows its label: the first that holds them is taken. */
const LABELS_FROM = [
  [480, "[@container(min-width:480px)]:inline"],
  [560, "[@container(min-width:560px)]:inline"],
  [640, "[@container(min-width:640px)]:inline"],
  [720, "[@container(min-width:720px)]:inline"],
  [840, "[@container(min-width:840px)]:inline"],
  [960, "[@container(min-width:960px)]:inline"],
  [1200, "[@container(min-width:1200px)]:inline"],
] as const

/** Room for the counter, «Еще» and the labelled buttons, px. */
const widthOf = (labels: readonly string[]) =>
  labels.reduce((sum, label) => sum + 54 + label.length * 7.3, 215)

const commandText = ({ label, count }: RowCommand, selectedCount: number | null) =>
  count === null || count === selectedCount ? label : `${label} (${format(count)})`

interface ListSelectionBarProps {
  /** Rows the commands work on, null when their number is not known. */
  selectedCount: number | null
  selectAllByFilter: boolean
  commands: readonly RowCommand[]
  onClear: () => void
}

/**
 * The commands of the ticked rows. It takes the place of the list's own buttons
 * in the toolbar, so the rows do not move under the pointer. A command says how
 * many rows it changes only when that is not all of the ticked ones. Where the
 * labels do not fit, the first command keeps its label and the rest are icons.
 */
export function ListSelectionBar({ selectedCount, selectAllByFilter, commands, onClear }: ListSelectionBarProps) {
  const buttons = commands.map((command) => ({ ...command, text: commandText(command, selectedCount) }))
  const needed = widthOf(buttons.map((button) => button.text))
  const labelled = (LABELS_FROM.find(([width]) => width >= needed) ?? LABELS_FROM[LABELS_FROM.length - 1])[1]
  return (
    <div role="toolbar" aria-label="Команды для выбранных строк" className="flex shrink-0 items-center gap-2">
      <Button type="button" variant="ghost" size="sm" className="tabular-nums" onClick={onClear}>
        {selectAllByFilter ? "Все: " : "Выбрано: "}
        {selectedCount === null ? "по отбору" : format(selectedCount)}
        <span className="sr-only">. Очистить выбор</span>
        <X className="ml-1.5 h-3.5 w-3.5" aria-hidden />
      </Button>
      <TooltipProvider delayDuration={300}>
        {buttons.map(({ key, text, icon: Icon, disabled, run }, index) => (
          <Tooltip key={key}>
            <TooltipTrigger asChild>
              <Button type="button" variant="outline" size="sm" aria-label={text} disabled={disabled} onClick={run}>
                <Icon className="h-3.5 w-3.5" aria-hidden />
                <span className={cn("ml-1.5 hidden", index === 0 ? "[@container(min-width:400px)]:inline" : labelled)}>{text}</span>
              </Button>
            </TooltipTrigger>
            <TooltipContent>{text}</TooltipContent>
          </Tooltip>
        ))}
      </TooltipProvider>
    </div>
  )
}

/** On a phone, in place of the list's title while cards are being ticked. */
export function ListPickingHeading({ selectedCount, selectAllByFilter, onClear }: Omit<ListSelectionBarProps, "commands">) {
  return (
    <div className="flex items-baseline justify-between gap-3">
      <span role="status" className="font-semibold tabular-nums">
        {selectAllByFilter ? "Выбраны все " : "Выбрано "}
        {selectedCount === null ? "по отбору" : format(selectedCount)}
      </span>
      {/* The padding makes it easy to hit without making the line taller. */}
      <button type="button" className="-mx-2 -my-3 rounded px-2 py-3 text-primary" onClick={onClear}>Отменить</button>
    </div>
  )
}

/** The commands of the ticked cards by name: a touch screen has no hints to explain an icon. What does not fit scrolls. */
export function ListPickingCommands({ selectedCount, commands }: Pick<ListSelectionBarProps, "selectedCount" | "commands">) {
  if (selectedCount === 0) return <p className="text-xs text-muted-foreground">Коснитесь записей, которые нужно выбрать</p>
  return (
    <div role="toolbar" aria-label="Команды для выбранных строк" className="-mx-4 flex min-w-0 flex-1 gap-1.5 overflow-x-auto px-4 [scrollbar-width:none]">
      {commands.map((command) => (
        <Button key={command.key} type="button" variant="outline" size="sm" className="shrink-0" disabled={command.disabled} onClick={command.run}>
          {commandText(command, selectedCount)}
        </Button>
      ))}
    </div>
  )
}
