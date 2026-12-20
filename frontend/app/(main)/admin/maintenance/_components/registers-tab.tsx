"use client"

import { Fragment, useState } from "react"
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  DatabaseZap,
  Loader2,
  RefreshCw,
  Wrench,
} from "lucide-react"

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import type { useRegisterMaintenance } from "@/hooks/useRegisterMaintenance"
import { formatDateTime } from "@/lib/format"
import { isSystemAdmin, useAuthStore } from "@/stores/useAuthStore"

type RegistersTabProps = ReturnType<typeof useRegisterMaintenance>

const pairs = (values: Record<string, string>) => Object.entries(values).map(([column, value]) => `${column}=${value}`).join(", ")

export function RegistersTab({ registers, checking, error, rebuildingKey, analyzing, check, rebuild, analyze }: RegistersTabProps) {
  // The server rebuilds for the administrator's role only, not for a granted system:admin.
  const canRebuild = useAuthStore((s) => isSystemAdmin(s.user))
  const [expandedKeys, setExpandedKeys] = useState<Set<string>>(new Set())
  const [confirming, setConfirming] = useState<NonNullable<typeof registers>[number] | null>(null)

  const toggleExpand = (key: string) => {
    setExpandedKeys((prev) => {
      const next = new Set(prev)
      if (next.has(key)) next.delete(key)
      else next.add(key)
      return next
    })
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="text-xs text-muted-foreground">
          {registers && `Регистров: ${registers.length}, с расхождениями: ${registers.filter((r) => r.mismatches > 0).length}`}
        </div>
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" onClick={() => void analyze()} disabled={analyzing}>
            {analyzing ? <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" /> : <DatabaseZap className="mr-1.5 h-3.5 w-3.5" />}
            Обновить статистику
          </Button>
          <Button size="sm" onClick={() => void check()} disabled={checking || rebuildingKey !== null}>
            {checking ? <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" /> : <RefreshCw className="mr-1.5 h-3.5 w-3.5" />}
            Проверить остатки
          </Button>
        </div>
      </div>

      {error && (
        <div className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
          {error}
        </div>
      )}

      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-sm">Остатки регистров накопления</CardTitle>
          <CardDescription className="text-xs">
            Проверка сравнивает сохранённые остатки с суммой движений. Пересчёт записывает остатки по движениям.
          </CardDescription>
        </CardHeader>
        <CardContent className="p-0">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="w-8" />
                <TableHead>Регистр</TableHead>
                <TableHead className="w-44">Таблица остатков</TableHead>
                <TableHead className="w-28">Статус</TableHead>
                <TableHead className="w-28 text-right">Расхождения</TableHead>
                <TableHead className="w-32 text-right">Действие</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {!registers || registers.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className="h-20 text-center text-xs text-muted-foreground">
                    {registers ? "В конфигурации нет регистров остатков" : "Остатки ещё не проверялись"}
                  </TableCell>
                </TableRow>
              ) : (
                registers.map((reg) => {
                  const isExpanded = expandedKeys.has(reg.registerKey)
                  const hasSamples = reg.samples.length > 0
                  return (
                    <Fragment key={reg.registerKey}>
                      <TableRow>
                        <TableCell>
                          {hasSamples && (
                            <Button
                              size="icon"
                              variant="ghost"
                              className="h-6 w-6"
                              aria-label={`Расхождения регистра «${reg.registerLabel}»`}
                              aria-expanded={isExpanded}
                              onClick={() => toggleExpand(reg.registerKey)}
                            >
                              {isExpanded ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
                            </Button>
                          )}
                        </TableCell>
                        <TableCell>
                          <div className="text-xs font-medium">{reg.registerLabel}</div>
                          <div className="text-xs text-muted-foreground">Проверен {formatDateTime(reg.checkedAt)}</div>
                        </TableCell>
                        <TableCell className="font-mono text-xs text-muted-foreground">{reg.balancesTable}</TableCell>
                        <TableCell>
                          {reg.mismatches === 0 ? (
                            <Badge variant="outline" className="gap-1 text-xs">
                              <CheckCircle2 className="h-3 w-3 text-success" />
                              OK
                            </Badge>
                          ) : (
                            <Badge variant="destructive" className="gap-1 text-xs">
                              <AlertTriangle className="h-3 w-3" />
                              Расхождение
                            </Badge>
                          )}
                        </TableCell>
                        <TableCell className="text-right font-mono text-xs tabular-nums">
                          {reg.mismatches}
                        </TableCell>
                        <TableCell className="text-right">
                          {canRebuild && (
                            <Button
                              size="sm"
                              variant={reg.mismatches > 0 ? "destructive" : "outline"}
                              className="h-7 text-xs"
                              disabled={checking || rebuildingKey !== null}
                              onClick={() => setConfirming(reg)}
                            >
                              {rebuildingKey === reg.registerKey ? (
                                <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
                              ) : (
                                <Wrench className="mr-1 h-3.5 w-3.5" />
                              )}
                              Пересчитать
                            </Button>
                          )}
                        </TableCell>
                      </TableRow>
                      {isExpanded && hasSamples && (
                        <TableRow className="bg-muted/30">
                          <TableCell colSpan={6} className="p-3">
                            <div className="mb-2 text-xs font-medium text-muted-foreground">
                              Расхождения: показано {reg.samples.length} из {reg.mismatches}. Количества и суммы — в единицах хранения.
                            </div>
                            <div className="space-y-1.5 font-mono text-xs">
                              {reg.samples.map((m, idx) => (
                                <div
                                  key={`${reg.registerKey}-drift-${idx}`}
                                  className="grid grid-cols-1 gap-2 rounded border border-border bg-background p-2 md:grid-cols-3"
                                >
                                  <div>
                                    <span className="text-muted-foreground">Измерения: </span>
                                    {pairs(m.dimensions)}
                                  </div>
                                  <div>
                                    <span className="text-muted-foreground">В остатках: </span>
                                    <span className="text-destructive">
                                      {pairs(m.stored)}
                                    </span>
                                  </div>
                                  <div>
                                    <span className="text-muted-foreground">По движениям: </span>
                                    <span className="text-success">
                                      {pairs(m.computed)}
                                    </span>
                                  </div>
                                </div>
                              ))}
                            </div>
                          </TableCell>
                        </TableRow>
                      )}
                    </Fragment>
                  )
                })
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      <AlertDialog open={confirming !== null} onOpenChange={(open) => !open && setConfirming(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Пересчитать остатки регистра «{confirming?.registerLabel}»?</AlertDialogTitle>
            <AlertDialogDescription>
              Пока идёт пересчёт, проведение по этому регистру ждёт его окончания. Перепроведение и отмена проведения
              ждут у любых документов.
              Запись о пересчёте попадёт в журнал событий.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Отмена</AlertDialogCancel>
            <AlertDialogAction onClick={() => { if (confirming) void rebuild(confirming) }}>Пересчитать</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
