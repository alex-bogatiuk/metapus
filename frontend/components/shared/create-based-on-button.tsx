"use client"

import { ChevronDown, FilePlus2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import type { MetadataCreateBasedOnDef } from "@/types/generated/http-contracts"

/**
 * «Создать на основании»: the documents this one fills. A form shows it only
 * for a document with something to create (see availableBasisTargets).
 */
export function CreateBasedOnButton({ targets, disabled, onCreate }: {
  targets: MetadataCreateBasedOnDef[]
  disabled?: boolean
  onCreate: (target: MetadataCreateBasedOnDef) => void
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="outline" size="sm" className="px-2.5" disabled={disabled} title="Создать на основании" aria-label="Создать на основании">
          <FilePlus2 className="h-3.5 w-3.5" />
          <ChevronDown className="ml-1.5 h-3.5 w-3.5 opacity-70" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-64">
        <DropdownMenuLabel className="text-xs font-medium text-muted-foreground">Создать на основании</DropdownMenuLabel>
        {targets.map((target) => (
          <DropdownMenuItem key={target.target} onClick={() => onCreate(target)}>{target.label}</DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
