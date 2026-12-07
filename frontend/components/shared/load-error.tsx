"use client"

import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { useMetadataStore } from "@/stores/useMetadataStore"

export function LoadError({ message, retry }: { message: string | null; retry: () => Promise<void> }) {
  return (
    <Alert variant="destructive">
      <AlertDescription>
        <p>{message}</p>
        <Button type="button" variant="outline" size="sm" onClick={() => void retry()}>Повторить</Button>
      </AlertDescription>
    </Alert>
  )
}

export function MetadataLoadError() {
  const fetchMetadata = useMetadataStore((s) => s.fetch)
  return (
    <div className="p-4">
      <LoadError message="Не удалось загрузить метаданные." retry={fetchMetadata} />
    </div>
  )
}
