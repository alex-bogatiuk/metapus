"use client"

import { useCallback, useState } from "react"
import { toast } from "sonner"

import { api } from "@/lib/api"
import type { RegisterIntegrityCheckResponse } from "@/types/generated/http-contracts"

type RegisterReport = RegisterIntegrityCheckResponse["registers"][number]

/**
 * Checks the balances of accumulation registers against their movements and
 * rebuilds them. A check sums every movement, so it runs only when asked for.
 */
export function useRegisterMaintenance() {
  const [registers, setRegisters] = useState<RegisterReport[] | null>(null)
  const [checking, setChecking] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [rebuildingKey, setRebuildingKey] = useState<string | null>(null)
  const [analyzing, setAnalyzing] = useState(false)

  const check = useCallback(async () => {
    setChecking(true)
    setError(null)
    try {
      setRegisters((await api.system.diagnostics.registerIntegrity()).registers)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось проверить регистры")
    } finally {
      setChecking(false)
    }
  }, [])

  const rebuild = useCallback(async (register: RegisterReport) => {
    setRebuildingKey(register.registerKey)
    try {
      const { writtenRows, deletedRows } = await api.system.diagnostics.rebuildRegisterBalances(register.registerKey)
      toast.success(`Регистр «${register.registerLabel}» пересчитан: записано строк ${writtenRows}, удалено ${deletedRows}`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Не удалось пересчитать остатки")
      setRebuildingKey(null)
      return
    }
    try {
      const { registers: [checked] } = await api.system.diagnostics.registerIntegrity(register.registerKey)
      setRegisters((all) => all?.map((r) => r.registerKey === checked?.registerKey ? checked : r) ?? null)
      setError(null)
    } catch {
      // What was checked before the rebuild no longer holds.
      setRegisters(null)
      setError(`Регистр «${register.registerLabel}» пересчитан, но проверить его ещё раз не удалось. Проверьте остатки снова`)
    } finally {
      setRebuildingKey(null)
    }
  }, [])

  const analyze = useCallback(async () => {
    setAnalyzing(true)
    try {
      const { tables } = await api.system.diagnostics.analyzeRegisters()
      toast.success(`Статистика обновлена, таблиц: ${tables.length}`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Не удалось обновить статистику")
    } finally {
      setAnalyzing(false)
    }
  }, [])

  return { registers, checking, error, rebuildingKey, analyzing, check, rebuild, analyze }
}
