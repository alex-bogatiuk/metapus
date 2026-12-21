"use client"

import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"

import { api } from "@/lib/api"
import type { PrintTemplateForm } from "@/types/generated/http-contracts"

export type { PrintTemplateForm }

const formKey = (form: Pick<PrintTemplateForm, "entityKey" | "formName">) => `${form.entityKey}/${form.formName}`

/**
 * The tenant's templates of print forms: the list of forms, the template of
 * the chosen one with its version, saving over that version, resetting to the
 * built-in page and previewing a template that is not saved yet.
 */
export function usePrintTemplates() {
  const [forms, setForms] = useState<PrintTemplateForm[] | null>(null)
  const [listError, setListError] = useState<string | null>(null)
  const [selected, setSelected] = useState<PrintTemplateForm | null>(null)
  const [saved, setSaved] = useState("")
  const [body, setBody] = useState("")
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState<"save" | "reset" | "preview" | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [previewHTML, setPreviewHTML] = useState<string | null>(null)

  const reload = useCallback(async () => {
    try {
      setForms((await api.system.printTemplates.list()).items)
      setListError(null)
    } catch (err) {
      setListError(err instanceof Error ? err.message : "Не удалось загрузить печатные формы")
    }
  }, [])

  useEffect(() => {
    let cancelled = false
    api.system.printTemplates.list().then(
      (res) => { if (!cancelled) setForms(res.items) },
      (err) => { if (!cancelled) setListError(err instanceof Error ? err.message : "Не удалось загрузить печатные формы") },
    )
    return () => { cancelled = true }
  }, [])

  const applyLoaded = useCallback((form: PrintTemplateForm, text: string) => {
    setSelected(form)
    setSaved(text)
    setBody(text)
    setForms((all) => all?.map((f) => (formKey(f) === formKey(form) ? form : f)) ?? null)
  }, [])

  const open = useCallback(async (form: PrintTemplateForm) => {
    setLoading(true)
    setError(null)
    setPreviewHTML(null)
    try {
      const res = await api.system.printTemplates.get(form.entityKey, form.formName)
      applyLoaded(res.form, res.body)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось открыть шаблон")
    } finally {
      setLoading(false)
    }
  }, [applyLoaded])

  const save = useCallback(async () => {
    if (!selected) return
    setBusy("save")
    setError(null)
    try {
      const res = await api.system.printTemplates.save(selected.entityKey, selected.formName, { body, version: selected.version })
      applyLoaded(res.form, res.body)
      toast.success(`Шаблон формы «${res.form.label}» сохранён`)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось сохранить шаблон")
    } finally {
      setBusy(null)
    }
  }, [selected, body, applyLoaded])

  const reset = useCallback(async () => {
    if (!selected?.customized) return
    setBusy("reset")
    setError(null)
    try {
      const res = await api.system.printTemplates.reset(selected.entityKey, selected.formName, { version: selected.version })
      applyLoaded(res.form, res.body)
      setPreviewHTML(null)
      toast.success(`Форма «${res.form.label}» печатается по стандартному шаблону`)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось вернуть стандартный шаблон")
    } finally {
      setBusy(null)
    }
  }, [selected, applyLoaded])

  const preview = useCallback(async (documentId: string) => {
    if (!selected) return
    setBusy("preview")
    setError(null)
    try {
      const res = await api.system.printTemplates.preview(selected.entityKey, selected.formName, {
        body, documentId: documentId.trim() || null,
      })
      setPreviewHTML(res.html)
    } catch (err) {
      setPreviewHTML(null)
      setError(err instanceof Error ? err.message : "Не удалось показать печатную форму")
    } finally {
      setBusy(null)
    }
  }, [selected, body])

  return {
    forms, listError, reload, selected, open, loading, body, setBody, dirty: body !== saved,
    busy, error, save, reset, preview, previewHTML,
  }
}
