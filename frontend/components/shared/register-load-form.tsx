"use client"

import { useState } from "react"
import useSWR from "swr"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { FileInput } from "@/components/shared/file-input"
import { ProcessingToolbar, ToolbarField } from "@/components/shared/processing-toolbar"
import { processingsApi } from "@/lib/api/processings"
import { uploadErrorMessage } from "@/lib/file-upload"
import { jsonObjectSchema } from "@/lib/json-value"
import type { ProcessingFormProps, ProcessingOutcomeProps } from "@/lib/processing-forms"
import {
    loadableRegisters, mapHeader, registerLoadParams, registerLoadProblems, registerLoadResult, registerLoadValues, registerSample,
    type FileColumn, type LoadableRegister, type RegisterLoadValues, type RegisterSample,
} from "@/lib/register-load"

const SKIP = "__skip"
// Codes and dates, not prose.
const plainText = { autoComplete: "off", autoCorrect: "off", autoCapitalize: "none", spellCheck: false } as const

async function readRegisters(key: string): Promise<LoadableRegister[]> {
    const registers = loadableRegisters((await processingsApi.preview(key, "registers", {})).data)
    if (!registers) throw new Error("Не удалось прочитать список регистров")
    return registers
}

async function readColumns(key: string, register: string, file: string): Promise<RegisterSample> {
    const sample = registerSample((await processingsApi.preview(key, "columns", { register, file })).data)
    if (!sample) throw new Error("Не удалось прочитать заголовки файла")
    return sample
}

function RequestError({ error }: { error: Error }) {
    return <p role="alert" className="text-sm text-destructive">{uploadErrorMessage(error)}</p>
}

/** Which field of the register every column of the file fills. */
function ColumnMapping({ register, sample, columns, disabled, onChange }: {
    register: LoadableRegister
    sample: RegisterSample
    columns: FileColumn[]
    disabled: boolean
    onChange: (columns: FileColumn[]) => void
}) {
    const byHeader = new Map(columns.map(item => [item.header, item.column]))
    const taken = new Set(byHeader.values())
    return (
        <div className="space-y-2">
            {sample.headers.map((header, index) => {
                const chosen = byHeader.get(header) ?? ""
                const examples = sample.rows.map(row => row[index]).filter(Boolean).slice(0, 3).join(" · ")
                return (
                    <div key={`${header}-${index}`} className="grid items-center gap-x-3 gap-y-1 sm:grid-cols-[14rem_16rem_minmax(0,1fr)]">
                        <span className="truncate text-sm" title={header}>{header || "Без заголовка"}</span>
                        <Select disabled={disabled || !header} value={chosen || SKIP}
                            onValueChange={value => onChange(mapHeader(columns, header, value === SKIP ? "" : value))}>
                            <SelectTrigger className="h-8 w-full" aria-label={`Поле для колонки «${header}»`}><SelectValue /></SelectTrigger>
                            <SelectContent>
                                <SelectItem value={SKIP}>Не загружать</SelectItem>
                                {register.columns.map(field => (
                                    <SelectItem key={field.column} value={field.column} disabled={taken.has(field.column) && field.column !== chosen}>
                                        {field.label}{field.required && " *"}
                                    </SelectItem>
                                ))}
                            </SelectContent>
                        </Select>
                        <span className="truncate text-sm text-muted-foreground" title={examples}>{examples}</span>
                    </div>
                )
            })}
        </div>
    )
}

/** What the load does with the records the register has already, and the period of the rows. */
function LoadTerms({ register, values, disabled, onChange }: {
    register: LoadableRegister
    values: RegisterLoadValues
    disabled: boolean
    onChange: (change: Partial<RegisterLoadValues>) => void
}) {
    const dimensions = register.columns.filter(field => field.dimension)
    const replace = values.mode === "replace"
    const scope = new Map(values.scope.map(item => [item.column, item.value]))
    const setScope = (column: string, value: string) =>
        onChange({ scope: [...values.scope.filter(item => item.column !== column), { column, value }] })
    return (
        <>
            <fieldset className="space-y-3" disabled={disabled}>
                <legend className="font-medium">Режим</legend>
                <RadioGroup value={values.mode} disabled={disabled} aria-label="Режим"
                    onValueChange={value => onChange({ mode: value === "replace" ? "replace" : "upsert" })}>
                    <div className="flex items-start gap-2">
                        <RadioGroupItem id="register-load-upsert" value="upsert" className="mt-1" aria-describedby="register-load-upsert-hint" />
                        <div className="space-y-1">
                            <Label htmlFor="register-load-upsert" className="font-normal">Добавить и обновить</Label>
                            <p id="register-load-upsert-hint" className="text-xs text-muted-foreground">Записи из файла заменят записи с теми же измерениями, остальные останутся.</p>
                        </div>
                    </div>
                    <div className="flex items-start gap-2">
                        <RadioGroupItem id="register-load-replace" value="replace" className="mt-1" disabled={dimensions.length === 0} aria-describedby="register-load-replace-hint" />
                        <div className="space-y-1">
                            <Label htmlFor="register-load-replace" className="font-normal">Заместить в области</Label>
                            <p id="register-load-replace-hint" className="text-xs text-muted-foreground">
                                {dimensions.length === 0 ? "Недоступно: у регистра нет измерений." : "Записи области, которых нет в файле, удалятся."}
                            </p>
                        </div>
                    </div>
                </RadioGroup>
            </fieldset>

            {replace && (
                <fieldset className="space-y-3" disabled={disabled}>
                    <legend className="font-medium">Область замещения</legend>
                    <p className="text-xs text-muted-foreground">Заполните хотя бы одно измерение. Справочники ищутся по коду или наименованию.</p>
                    <div className="grid gap-4 sm:grid-cols-2">
                        {dimensions.map(field => (
                            <div key={field.column} className="space-y-1.5">
                                <Label htmlFor={`register-load-scope-${field.column}`}>{field.label}</Label>
                                <Input {...plainText} id={`register-load-scope-${field.column}`} value={scope.get(field.column) ?? ""}
                                    onChange={event => setScope(field.column, event.target.value)} />
                            </div>
                        ))}
                    </div>
                </fieldset>
            )}

            {register.periodicity !== "none" && (
                <div className="max-w-sm space-y-1.5">
                    <Label htmlFor="register-load-period">Период{replace && <span className="text-destructive" aria-hidden="true"> *</span>}</Label>
                    <Input {...plainText} id="register-load-period" value={values.period} disabled={disabled} required={replace}
                        aria-describedby="register-load-period-hint" onChange={event => onChange({ period: event.target.value })} />
                    <p id="register-load-period-hint" className="text-xs text-muted-foreground">
                        {register.periodicity === "second" ? "ДД.ММ.ГГГГ или ДД.ММ.ГГГГ чч:мм:сс." : "ДД.ММ.ГГГГ."}
                        {replace ? " Замещаются записи этого периода." : " Один для всех строк, если в файле нет колонки периода."}
                    </p>
                </div>
            )}
        </>
    )
}

/** The form of the loading of information registers: the register, the file, its columns and the mode. */
export function RegisterLoadForm({ meta, values: raw, onChange, disabled, execute }: ProcessingFormProps) {
    const [sending, setSending] = useState(false)
    const stored = registerLoadValues(raw)
    const registers = useSWR(["register-load-registers", meta.key], () => readRegisters(meta.key), { revalidateOnFocus: false })
    const register = registers.data?.find(item => item.key === stored.register) ?? (registers.data?.length === 1 ? registers.data[0] : undefined)
    const values = { ...stored, register: register?.key ?? "" }
    const { data: sample, error, isLoading } = useSWR(register && values.file ? ["register-load-columns", meta.key, register.key, values.file] : null,
        () => readColumns(meta.key, values.register, values.file), { revalidateOnFocus: false, revalidateIfStale: false, shouldRetryOnError: false })
    const columns = values.columns ?? sample?.columns ?? []
    const busy = disabled || sending
    const change = (next: Partial<RegisterLoadValues>) => {
        const { columns: corrected, ...rest } = { ...values, ...next }
        onChange(corrected ? { ...rest, columns: corrected } : rest)
    }

    if (registers.error) return <RequestError error={registers.error} />
    if (!registers.data) return <p role="status" className="pt-4">Загрузка списка регистров…</p>
    if (registers.data.length === 0) return <p className="pt-4 text-sm text-muted-foreground">Нет регистров, которые вы можете загружать из файла.</p>

    const problems = register && sample ? registerLoadProblems(register, values, columns) : []
    const blocked = busy || !register || !sample || problems.length > 0
    const run = (command: string) => void execute(command, false, registerLoadParams(values, columns))
    return (
        <div className="space-y-6">
            <ProcessingToolbar>
                <ToolbarField label="Регистр" htmlFor="register-load-register" className="w-80">
                    <Select value={values.register} disabled={busy} onValueChange={key => change({ register: key, columns: undefined, scope: [], mode: "upsert", period: "" })}>
                        <SelectTrigger id="register-load-register" className="w-full"><SelectValue placeholder="Выберите регистр" /></SelectTrigger>
                        <SelectContent>
                            {registers.data.map(item => <SelectItem key={item.key} value={item.key}>{item.label}</SelectItem>)}
                        </SelectContent>
                    </Select>
                </ToolbarField>
                <Button type="button" variant="outline" disabled={blocked} onClick={() => run("check")}>Проверить</Button>
                <Button type="button" disabled={blocked} onClick={() => run("load")}>Загрузить</Button>
            </ProcessingToolbar>

            {register && (
                <section className="max-w-3xl space-y-2" aria-labelledby="register-load-file">
                    <h2 id="register-load-file" className="font-medium">Файл</h2>
                    <FileInput id="file" label="Файл для загрузки" value={values.file} disabled={disabled} target={processingsApi.fileTarget(meta.key)}
                        onChange={file => change({ file, columns: undefined })} onBusy={setSending} />
                    <p className="text-xs text-muted-foreground">XLSX до 100 МБ, CSV или TXT до 1 ГБ. Первая строка — заголовки колонок.</p>
                    {isLoading && <p role="status" className="text-sm">Чтение заголовков…</p>}
                    {error && <RequestError error={error} />}
                </section>
            )}

            {register && sample && <>
                <section className="space-y-3" aria-labelledby="register-load-columns">
                    <h2 id="register-load-columns" className="font-medium">Колонки</h2>
                    <ColumnMapping register={register} sample={sample} columns={columns} disabled={busy} onChange={next => change({ columns: next })} />
                </section>
                <LoadTerms register={register} values={values} disabled={busy} onChange={change} />
                <p className="text-sm text-muted-foreground">
                    {problems.length > 0 ? problems.join(" ")
                        : "Проверка ничего не записывает. Загрузка запишет все строки или, если в файле есть ошибки, ни одной."}
                </p>
            </>}
        </div>
    )
}

/** What a load has written, or what a check found, with the load it allows. */
export function RegisterLoadOutcome({ meta, command, job, disabled, execute }: ProcessingOutcomeProps) {
    const result = job.result.data === undefined ? undefined : registerLoadResult(job.result.data)
    const check = command.key === "check"
    const { data: params, error } = useSWR(result && check ? ["processing-parameters", meta.key, command.key, job.id] : null,
        async () => jsonObjectSchema.parse(await processingsApi.parameters(meta.key, command.key, job.id)), { revalidateOnFocus: false })
    if (!result) return null
    const counters = check
        ? [{ label: "Будет записано", value: result.wouldWrite }, { label: "Будет удалено", value: result.wouldDelete }]
        : [{ label: "Записано", value: result.written }, { label: "Удалено", value: result.deleted }]
    const nothing = check && result.wouldWrite + result.wouldDelete === 0
    return (
        <div className="space-y-4">
            <dl className="grid max-w-md grid-cols-2 gap-3">
                {counters.map(counter => (
                    <div key={counter.label} className="rounded-md border p-2">
                        <dt className="text-xs text-muted-foreground">{counter.label}</dt>
                        <dd className="text-lg font-medium tabular-nums">{counter.value.toLocaleString("ru-RU")}</dd>
                    </div>
                ))}
            </dl>
            {error && <p role="alert">Не удалось прочитать параметры проверки. Вернитесь к параметрам и проверьте файл снова.</p>}
            {params && (
                <div className="space-y-2">
                    <Button type="button" disabled={disabled || nothing} onClick={() => void execute("load", params)}>Загрузить</Button>
                    <p className="text-xs text-muted-foreground">
                        {nothing ? "Загружать нечего: регистр не изменится." : "Загрузка ещё раз проверит файл и запишет всё сразу или ничего."}
                    </p>
                </div>
            )}
        </div>
    )
}
