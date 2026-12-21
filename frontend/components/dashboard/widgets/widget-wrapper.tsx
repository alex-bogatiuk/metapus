"use client"
import { usePermissions } from "@/hooks/use-permissions"
import { Suspense, useCallback, useState } from "react"
import { ErrorBoundary } from "react-error-boundary"
import { X, Settings2 } from "lucide-react"
import { widgetRegistry } from "@/lib/widget-registry"
import { SIZE_LABELS, type WidgetPlacement, type WidgetSize } from "@/types/dashboard"
import { useDashboardStore } from "@/stores/useDashboardStore"
import { useAuthStore, isSystemAdmin } from "@/stores/useAuthStore"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } from "@/components/ui/dialog"
import { Field, FieldLabel } from "@/components/ui/field"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { WidgetConfigPanel } from "./widget-config-panel"
import { CompactRowsProvider } from "./compact-rows"
import { useWidgetDragHandle } from "./drag-handle"

export function WidgetWrapper({ placement, isEditMode, onCompactRows }: { placement: WidgetPlacement; isEditMode: boolean; onCompactRows?: (instanceId: string, rows: number | null) => void }) {
  const { has } = usePermissions()
  const definition = widgetRegistry.get(placement.widgetType)
  const removeWidget = useDashboardStore(s => s.removeWidget)
  const updateWidgetConfig = useDashboardStore(s => s.updateWidgetConfig)
  const updateWidget = useDashboardStore(s => s.updateWidget)
  const handle = useWidgetDragHandle()
  const user = useAuthStore(s => s.user)
  const [open, setOpen] = useState(false)
  const [config, setConfig] = useState(placement.config)
  const [size, setSize] = useState<WidgetSize>(placement.size)
  const instanceId = placement.instanceId
  const reportRows = useCallback((rows: number | null) => onCompactRows?.(instanceId, rows), [onCompactRows, instanceId])
  if (!definition || (definition.adminOnly && !isSystemAdmin(user))) {
    return <Card className="flex h-full items-center justify-center p-4 text-sm text-muted-foreground">Этот виджет доступен администратору системы.</Card>
  }
  if (definition.requiredPermission && !has(definition.requiredPermission)) {
    return <Card className="flex h-full items-center justify-center p-4 text-sm text-muted-foreground">Недостаточно прав для просмотра этого виджета.</Card>
  }
  const Component = definition.component
  const settings = () => {
    setConfig(placement.config)
    setSize(placement.size)
    setOpen(true)
  }
  return <Card data-widget-type={placement.widgetType} data-widget-id={placement.instanceId} className="relative flex h-full min-w-0 flex-col overflow-hidden">
    {isEditMode && <div className="flex shrink-0 items-center justify-between border-b bg-muted/50 px-2 py-1">
      {handle ?? <span className="truncate px-1 text-xs text-muted-foreground">{definition.label}</span>}
      <div className="flex gap-1"><Button variant="ghost" size="icon" className="h-7 w-7" aria-label={`Настроить: ${definition.label}`} onClick={settings}><Settings2 /></Button><Button variant="ghost" size="icon" className="h-7 w-7" aria-label={`Удалить: ${definition.label}`} onClick={() => removeWidget(placement.instanceId)}><X /></Button></div>
    </div>}
    <ErrorBoundary fallbackRender={({ resetErrorBoundary }) => <div className="space-y-2 p-4"><p>Не удалось показать виджет.</p><Button variant="outline" size="sm" onClick={resetErrorBoundary}>Повторить</Button></div>} resetKeys={[placement.widgetType]}>
      <CompactRowsProvider value={reportRows}><Suspense fallback={<Skeleton className="m-4 h-20" />}><Component placement={placement} config={placement.config} isEditMode={isEditMode} onConfigChange={next => updateWidgetConfig(placement.instanceId, next)} /></Suspense></CompactRowsProvider>
    </ErrorBoundary>
    <Dialog open={open} onOpenChange={setOpen}><DialogContent><DialogHeader><DialogTitle>{definition.label}</DialogTitle><DialogDescription>Настройте размер и содержимое этого экземпляра. Если ряд станет шире страницы, виджет перейдёт в новый ряд ниже.</DialogDescription></DialogHeader><Field><FieldLabel>Размер</FieldLabel><ToggleGroup type="single" variant="outline" value={size} className="flex-wrap justify-start" onValueChange={v => { if (definition.allowedSizes.includes(v as WidgetSize)) setSize(v as WidgetSize) }}>{definition.allowedSizes.map(s => <ToggleGroupItem key={s} value={s}>{SIZE_LABELS[s]}</ToggleGroupItem>)}</ToggleGroup></Field><WidgetConfigPanel definition={definition} config={config} onConfigChange={setConfig} /><DialogFooter><Button variant="outline" onClick={() => setOpen(false)}>Отмена</Button><Button onClick={() => { updateWidget(placement.instanceId, { size, config }); setOpen(false) }}>Применить</Button></DialogFooter></DialogContent></Dialog>
  </Card>
}
