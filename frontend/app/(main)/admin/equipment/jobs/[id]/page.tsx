"use client"

import Link from "next/link"
import { useParams } from "next/navigation"
import { useCallback, useState } from "react"
import { ArrowLeft, Cpu } from "lucide-react"

import { PermissionGate } from "@/components/auth/permission-gate"
import { EquipmentJobCard } from "@/components/equipment/job-card"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { ScrollArea } from "@/components/ui/scroll-area"
import { usePermissions } from "@/hooks/use-permissions"
import { useTabTitle } from "@/hooks/useTabTitle"
import { UUID_PATH_PARAM_RE } from "@/lib/api"
import { formatOperationLabel } from "@/lib/equipment"
import { EQUIPMENT_DIAGNOSE, EQUIPMENT_READ } from "@/lib/system-permissions"
import type { EquipmentJob } from "@/types/generated/http-contracts"

function EquipmentJobDetailContent() {
  const params = useParams<{ id: string }>()
  const jobId = typeof params?.id === "string" ? params.id : ""
  const validUuid = UUID_PATH_PARAM_RE.test(jobId)

  const permissions = usePermissions()
  const canDiagnose = permissions.has(EQUIPMENT_READ) && permissions.has(EQUIPMENT_DIAGNOSE)
  const [loadedJob, setLoadedJob] = useState<EquipmentJob | null>(null)

  useTabTitle(
    loadedJob
      ? `${formatOperationLabel(loadedJob.operation)} · ${loadedJob.id.slice(0, 8)}`
      : validUuid
        ? jobId.slice(0, 8)
        : undefined,
    "Задание оборудования",
  )

  const handleUpdated = useCallback((job: EquipmentJob) => {
    setLoadedJob(job)
  }, [])

  const backHref = loadedJob
    ? `/admin/equipment?workplace=${encodeURIComponent(loadedJob.workplaceId)}`
    : "/admin/equipment"

  return (
    <div className="flex h-full min-w-0 flex-col overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-3 sm:px-6">
        <div className="flex min-w-0 items-center gap-2.5">
          <Cpu className="size-5 shrink-0 text-primary" aria-hidden />
          <div className="min-w-0">
            <h1 className="truncate text-base font-semibold tracking-tight">
              Карточка задания оборудования
            </h1>
            <p className="truncate font-mono text-xs text-muted-foreground">
              {jobId || "—"}
            </p>
          </div>
        </div>

        <Button type="button" variant="outline" size="sm" className="min-h-10 sm:min-h-9" asChild>
          <Link href={backHref}>
            <ArrowLeft data-icon="inline-start" />
            К оборудованию
          </Link>
        </Button>
      </div>

      <ScrollArea fitWidth className="flex-1 min-h-0">
        <div className="mx-auto flex w-full max-w-3xl min-w-0 flex-col gap-4 p-4 sm:p-6">
          {!validUuid ? (
            <Alert variant="destructive">
              <AlertTitle>Некорректный идентификатор задания</AlertTitle>
              <AlertDescription>
                Проверьте ссылку на карточку задания или откройте задание из истории рабочего места.
              </AlertDescription>
            </Alert>
          ) : (
            <EquipmentJobCard
              jobId={jobId}
              canDiagnose={canDiagnose}
              standalone
              routePrefix={`/admin/equipment/jobs/${jobId}`}
              onUpdated={handleUpdated}
            />
          )}
        </div>
      </ScrollArea>
    </div>
  )
}

export default function EquipmentJobDetailPage() {
  return (
    <PermissionGate permission={EQUIPMENT_READ} subject="карточке задания оборудования">
      <EquipmentJobDetailContent />
    </PermissionGate>
  )
}
