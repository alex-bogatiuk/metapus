"use client"

import { useState } from "react"
import { Loader2, RefreshCw, StopCircle } from "lucide-react"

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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useProcessMonitor } from "@/hooks/useProcessMonitor"
import { formatDateTime } from "@/lib/format"
import type { DiagnosticsDBProcess, DiagnosticsLockChainNode } from "@/types/generated/http-contracts"

const stateLabels: Record<string, string> = {
  active: "Выполняет запрос",
  idle: "Свободно",
  "idle in transaction": "Открытая транзакция",
  "idle in transaction (aborted)": "Прерванная транзакция",
}

const stateLabel = ({ state, backendType }: DiagnosticsDBProcess) =>
  backendType === "autovacuum worker" ? "Автоочистка" : stateLabels[state] ?? (state || "Скрыто: другая роль")

function formatMs(ms: number): string {
  if (ms < 1000) return `${ms} мс`
  const seconds = Math.floor(ms / 1000)
  if (seconds < 60) return `${seconds} с`
  if (seconds < 3600) return `${Math.floor(seconds / 60)} мин ${seconds % 60} с`
  return `${Math.floor(seconds / 3600)} ч ${Math.floor((seconds % 3600) / 60)} мин`
}

function LockChain({ node, processes }: { node: DiagnosticsLockChainNode; processes: Map<number, DiagnosticsDBProcess> }) {
  const process = processes.get(node.pid)
  return (
    <li>
      <div className="flex items-center gap-2 py-1 text-xs">
        <span className="font-mono font-medium">{node.pid}</span>
        {process && (
          <>
            <span className="shrink-0">{stateLabel(process)}</span>
            <span className="shrink-0 tabular-nums text-muted-foreground">{formatMs(process.durationMs)}</span>
            <code className="truncate text-muted-foreground" title={process.queryPreview}>{process.queryPreview}</code>
          </>
        )}
      </div>
      {node.blocked.length > 0 && (
        <ul className="ml-2 border-l border-border pl-4">
          {node.blocked.map((child) => <LockChain key={child.pid} node={child} processes={processes} />)}
        </ul>
      )}
    </li>
  )
}

export function ProcessesTab() {
  const [refreshSec, setRefreshSec] = useState(0)
  const { snapshot, loading, error, cancelling, refresh, cancel } = useProcessMonitor(refreshSec)
  const [confirming, setConfirming] = useState<DiagnosticsDBProcess | null>(null)
  const processes = snapshot?.processes ?? []
  const requests = snapshot?.requests ?? []

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="text-xs text-muted-foreground">
          {snapshot && `Снимок ${formatDateTime(snapshot.capturedAt)}. Подключений: ${processes.length}, ждут блокировку: ${processes.filter((p) => p.waitsForLock).length}`}
        </div>
        <div className="flex items-center gap-2">
          <Select value={String(refreshSec)} onValueChange={(value) => setRefreshSec(Number(value))}>
            <SelectTrigger className="h-8 w-44 text-xs" aria-label="Автообновление">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="0">Обновлять вручную</SelectItem>
              <SelectItem value="5">Каждые 5 секунд</SelectItem>
              <SelectItem value="15">Каждые 15 секунд</SelectItem>
            </SelectContent>
          </Select>
          <Button size="sm" variant="outline" onClick={() => void refresh()} disabled={loading}>
            {loading ? <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" /> : <RefreshCw className="mr-1.5 h-3.5 w-3.5" />}
            Обновить
          </Button>
        </div>
      </div>

      {error && (
        <div className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
          {error}
        </div>
      )}

      {snapshot && snapshot.lockChains.length > 0 && (
        <Card className="border-destructive/40">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm">Кто кого ждёт</CardTitle>
            <CardDescription className="text-xs">
              Верхний процесс держит блокировку, вложенные ждут. Открытую транзакцию без запроса отсюда не отменить: её
              закрывает программа, которая её начала.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <ul aria-label="Цепочки блокировок">
              {snapshot.lockChains.map((root) => (
                <LockChain key={root.pid} node={root} processes={new Map(processes.map((p) => [p.pid, p]))} />
              ))}
            </ul>
          </CardContent>
        </Card>
      )}

      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-sm">Процессы базы данных</CardTitle>
          <CardDescription className="text-xs">
            Подключения серверов и воркеров к базе организации и её автоочистка. Значения в тексте запросов скрыты.
          </CardDescription>
        </CardHeader>
        <CardContent className="p-0">
          <Table className="min-w-4xl table-fixed">
            <TableHeader>
              <TableRow>
                <TableHead className="w-20">Процесс</TableHead>
                <TableHead className="w-44">Состояние</TableHead>
                <TableHead className="w-28 text-right">Длится</TableHead>
                <TableHead className="w-28 text-right">Транзакция</TableHead>
                <TableHead className="w-36">Ждёт</TableHead>
                <TableHead>Запрос</TableHead>
                <TableHead className="w-32" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {processes.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={7} className="h-20 text-center text-xs text-muted-foreground">
                    {snapshot ? "Других подключений к базе нет" : loading ? "Загрузка…" : "Нет данных"}
                  </TableCell>
                </TableRow>
              ) : (
                processes.map((process) => (
                  <TableRow key={process.pid}>
                    <TableCell className="font-mono text-xs">{process.pid}</TableCell>
                    <TableCell>
                      <Badge variant={process.state === "active" ? "default" : "secondary"} className="whitespace-nowrap text-xs">
                        {stateLabel(process)}
                      </Badge>
                    </TableCell>
                    <TableCell className="text-right text-xs tabular-nums">{formatMs(process.durationMs)}</TableCell>
                    <TableCell className="text-right text-xs tabular-nums">
                      {process.transactionMs === undefined ? "—" : formatMs(process.transactionMs)}
                    </TableCell>
                    <TableCell className="text-xs text-destructive">
                      {process.blockingPids.length > 0 ? (
                        <span className="font-mono">{process.blockingPids.join(", ")}</span>
                      ) : (
                        process.waitsForLock && "Блокировку, источник не виден"
                      )}
                    </TableCell>
                    <TableCell className="truncate font-mono text-xs text-muted-foreground" title={process.queryPreview}>
                      {process.queryPreview || "—"}
                    </TableCell>
                    <TableCell className="text-right">
                      {process.state === "active" && process.backendType === "client backend" && (
                        <Button
                          size="sm"
                          variant="outline"
                          className="h-7 text-xs"
                          disabled={cancelling !== null}
                          onClick={() => setConfirming(process)}
                        >
                          {cancelling === process.pid ? (
                            <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
                          ) : (
                            <StopCircle className="mr-1 h-3.5 w-3.5" />
                          )}
                          Отменить
                        </Button>
                      )}
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-sm">Запросы к серверу{snapshot?.instance && ` ${snapshot.instance}`}</CardTitle>
          <CardDescription className="text-xs">
            Запросы пользователей организации к одному экземпляру сервера, включая запрос этого списка. У других экземпляров
            списки свои, следующее обновление может попасть к другому.
          </CardDescription>
        </CardHeader>
        <CardContent className="p-0">
          <Table className="min-w-4xl table-fixed">
            <TableHeader>
              <TableRow>
                <TableHead>Маршрут</TableHead>
                <TableHead className="w-56">Пользователь</TableHead>
                <TableHead className="w-28 text-right">Длится</TableHead>
                <TableHead className="w-72">Номер запроса</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {requests.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={4} className="h-16 text-center text-xs text-muted-foreground">
                    {loading ? "Загрузка…" : "Нет данных"}
                  </TableCell>
                </TableRow>
              ) : (
                requests.map((request, index) => (
                  <TableRow key={index}>
                    <TableCell className="truncate font-mono text-xs" title={request.route}>{request.method} {request.route}</TableCell>
                    <TableCell className="truncate text-xs">{request.userEmail || request.userId || "—"}</TableCell>
                    <TableCell className="text-right text-xs tabular-nums">{formatMs(request.durationMs)}</TableCell>
                    <TableCell className="font-mono text-xs text-muted-foreground">{request.requestId}</TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      <AlertDialog open={confirming !== null} onOpenChange={(open) => !open && setConfirming(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Отменить запрос процесса {confirming?.pid}?</AlertDialogTitle>
            <AlertDialogDescription>
              Действие, которое ждёт этот запрос, завершится ошибкой, а его транзакция откатится. Если запрос закончится в
              тот же миг, отмениться может следующий запрос этого подключения. Запись попадёт в журнал событий.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <code className="max-h-40 overflow-auto break-words rounded-md border border-border bg-muted/30 p-2 text-xs">
            {confirming?.queryPreview}
          </code>
          <AlertDialogFooter>
            <AlertDialogCancel>Не отменять</AlertDialogCancel>
            <AlertDialogAction onClick={() => { if (confirming) void cancel(confirming) }}>Отменить запрос</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
