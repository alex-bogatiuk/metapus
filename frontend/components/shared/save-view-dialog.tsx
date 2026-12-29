"use client"

/**
 * SaveViewDialog — names the current list state to save it as a view («отбор»), or
 * gives a saved one another name. A new view is also personal or shared.
 */

import { useState, useCallback } from "react"
import {
    Dialog,
    DialogContent,
    DialogHeader,
    DialogTitle,
    DialogFooter,
    DialogDescription,
} from "@/components/ui/dialog"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import type { ViewVisibility } from "@/types/list-view"
import { isImeComposing } from "@/lib/keyboard-utils"

interface SaveViewDialogProps {
    /** The name of the saved view to rename; without it a new one is saved. */
    renamed?: string
    onClose: () => void
    onSave: (name: string, visibility: ViewVisibility) => Promise<void>
    onCloseAutoFocus?: (event: Event) => void
}

export function SaveViewDialog({ renamed, onClose, onSave, onCloseAutoFocus }: SaveViewDialogProps) {
    const [name, setName] = useState(renamed ?? "")
    const [visibility, setVisibility] = useState<ViewVisibility>("personal")
    const [saving, setSaving] = useState(false)

    const handleSave = useCallback(async () => {
        if (!name.trim()) return
        setSaving(true)
        try {
            await onSave(name.trim(), visibility)
            onClose()
        } catch {
            // Error is logged by the hook — dialog stays open for retry.
        } finally {
            setSaving(false)
        }
    }, [name, visibility, onSave, onClose])

    return (
        <Dialog open onOpenChange={(open) => { if (!open) onClose() }}>
            <DialogContent className="sm:max-w-[360px]" onCloseAutoFocus={onCloseAutoFocus}>
                <DialogHeader>
                    <DialogTitle className="text-sm">{renamed === undefined ? "Сохранить отбор" : "Переименовать отбор"}</DialogTitle>
                    <DialogDescription className={renamed === undefined ? "text-xs" : "sr-only"}>
                        {renamed === undefined ? "Запомнит условия, колонки и порядок строк этого списка." : "Новое наименование отбора"}
                    </DialogDescription>
                </DialogHeader>

                <div className="flex flex-col gap-3 py-2">
                    <div className="flex flex-col gap-1.5">
                        <Label htmlFor="view-name" className="text-xs">
                            Наименование
                        </Label>
                        <Input
                            id="view-name"
                            className="h-8 text-sm"
                            placeholder="Не проведённые, За сегодня..."
                            value={name}
                            onChange={(e) => setName(e.target.value)}
                            onKeyDown={(e) => {
                                if (e.key === "Enter" && !isImeComposing(e)) {
                                    e.preventDefault()
                                    handleSave()
                                }
                            }}
                            autoFocus
                        />
                    </div>

                    {renamed === undefined && <div className="flex flex-col gap-1.5">
                        <Label className="text-xs">Доступность</Label>
                        <ToggleGroup
                            type="single"
                            variant="outline"
                            value={visibility}
                            onValueChange={(val) => {
                                if (val) setVisibility(val as ViewVisibility)
                            }}
                            className="w-full gap-0 -space-x-px"
                        >
                            <ToggleGroupItem
                                value="personal"
                                className="h-7 text-[11px] px-3 flex-1 rounded-none rounded-l-md data-[state=on]:z-10"
                            >
                                Личный
                            </ToggleGroupItem>
                            <ToggleGroupItem
                                value="shared"
                                className="h-7 text-[11px] px-3 flex-1 rounded-none rounded-r-md data-[state=on]:z-10"
                            >
                                Общий
                            </ToggleGroupItem>
                        </ToggleGroup>
                    </div>}
                </div>

                <DialogFooter>
                    <Button
                        variant="outline"
                        size="sm"
                        onClick={onClose}
                        disabled={saving}
                    >
                        Отмена
                    </Button>
                    <Button
                        size="sm"
                        onClick={handleSave}
                        disabled={saving || !name.trim()}
                    >
                        {saving ? "Сохранение..." : "Сохранить"}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    )
}
