"use client"

import { useRouter } from "next/navigation"
import { OptionCreateGate } from "@/components/shared/option-create-gate"
import { FormToolbar } from "@/components/shared/form-toolbar"
import { CounterpartyForm } from "@/components/catalogs/counterparty-form"
import { useCatalogForm } from "@/hooks/useCatalogForm"
import { api } from "@/lib/api"
import { createFormDraftKey } from "@/stores/useFormDraftStore"
import { INITIAL_COUNTERPARTY_STATE, counterpartyFieldRules, mapCounterpartyToCreate } from "@/lib/counterparty-form"

const formKey = createFormDraftKey<typeof INITIAL_COUNTERPARTY_STATE>("frontend/app/(main)/catalogs/counterparties/new/page.tsx")

export default function NewCounterpartyPage() {
  return <OptionCreateGate entity="counterparty"><NewCounterpartyForm /></OptionCreateGate>
}

function NewCounterpartyForm() {
  const router = useRouter()
  const { f, update, handleChange, handleSave, saving, error, fieldErrors, fieldProps, entityLabel } = useCatalogForm({
    draftKey: formKey,
    entityName: "Контрагент",
    entityKey: "counterparty",
    initialState: INITIAL_COUNTERPARTY_STATE,
    api: { create: api.counterparties.create },
    listPath: "/catalogs/counterparties",
    fieldRules: counterpartyFieldRules,
    titleField: s => s.name || undefined,
    mapToCreate: mapCounterpartyToCreate,
  })

  return (
    <div className="flex h-full flex-col">
      <FormToolbar
        title={`${entityLabel} (создание)`}
        primaryAction={{
          label: saving ? "Сохранение…" : "Записать и закрыть",
          variant: "default",
          onClick: () => handleSave(true),
        }}
        secondaryActions={[
          { label: "Записать", onClick: () => handleSave(false) },
        ]}
        backHref="/catalogs/counterparties"
        onClose={() => router.push("/catalogs/counterparties")}
      />

      {error && (
        <div className="bg-destructive/10 border-b border-destructive/20 px-4 py-2 text-sm text-destructive">{error}</div>
      )}

      <CounterpartyForm value={f} fieldErrors={fieldErrors} fieldProps={fieldProps} onChange={patch => { update(patch); handleChange() }} />
    </div>
  )
}
