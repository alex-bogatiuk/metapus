"use client"

import Link from "next/link"
import { useSearchParams } from "next/navigation"
import { useEffect, useState } from "react"
import { ArrowLeft, BellRing, CalendarClock, Car, CheckCircle2, Plus, RefreshCw, Search, ShieldAlert, UserRound, Wrench } from "lucide-react"
import { ProcessingToolbar } from "@/components/shared/processing-toolbar"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { usePermissions } from "@/hooks/use-permissions"
import { useLatestRequest } from "@/hooks/useLatestRequest"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import {
  CHANNEL_LABELS,
  CLIENT_DOSSIER_KEY,
  CONSENT_LABELS,
  fetchCustomerDossier,
  fetchVehicleDossier,
  formatDateTime,
  formatMoneyMinor,
  formatShortDate,
  INTERACTION_STATE_LABELS,
  searchDossier,
  type CustomerDossier,
  type DossierSearchResult,
  type InstalledEquipment,
  type Trustee,
  type VehicleDocument,
  type VehicleDossier,
  type VehicleSummary,
  type WorkVisit,
} from "../lib/dossier"
import { SERVICE_APPOINTMENTS_KEY } from "../lib/service-appointments"
import { SERVICE_REMINDERS_KEY } from "../lib/service-reminders"
import { CompleteServiceDialog, EquipmentDialog, NextServiceDialog, TrusteeDialog, VehicleDocumentDialog } from "./dossier-dialogs"

function navigateDossier(params: { customer?: string; vehicle?: string }) {
  const next = new URL(window.location.href)
  next.searchParams.delete("customer")
  next.searchParams.delete("vehicle")
  if (params.customer) next.searchParams.set("customer", params.customer)
  if (params.vehicle) next.searchParams.set("vehicle", params.vehicle)
  window.history.pushState(null, "", next)
}

export function ClientDossierPage({ meta }: ProcessingFormProps) {
  const url = useSearchParams()
  const { has } = usePermissions()
  const customerId = url.get("customer") ?? ""
  const vehicleId = url.get("vehicle") ?? ""
  const can = (cmd: string) => meta.commands.some((c) => c.key === cmd)
  const canReminders = has(`processing:${SERVICE_REMINDERS_KEY}:run`)
  const canCompleteService = has(`processing:${SERVICE_REMINDERS_KEY}:complete_service`)

  const [query, setQuery] = useState("")
  const [searchResult, setSearchResult] = useState<DossierSearchResult>()
  const [customerData, setCustomerData] = useState<CustomerDossier>()
  const [vehicleData, setVehicleData] = useState<VehicleDossier>()
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState("")
  const [revision, setRevision] = useState(0)
  const [urlTick, setUrlTick] = useState(0)
  const requests = useLatestRequest()

  useEffect(() => {
    const onPop = () => setUrlTick((n) => n + 1)
    window.addEventListener("popstate", onPop)
    return () => window.removeEventListener("popstate", onPop)
  }, [])

  const openCustomer = (id: string) => {
    navigateDossier({ customer: id })
    setUrlTick((n) => n + 1)
  }
  const openVehicle = (id: string) => {
    navigateDossier({ vehicle: id })
    setUrlTick((n) => n + 1)
  }
  const backToSearch = () => {
    navigateDossier({})
    setUrlTick((n) => n + 1)
  }

  useEffect(() => {
    const active = requests.begin()
    async function load() {
      setError("")
      if (customerId) {
        setLoading(true)
        setVehicleData(undefined)
        setCustomerData((prev) => (prev?.profile.id === customerId ? prev : undefined))
        const data = await fetchCustomerDossier(customerId)
        if (active()) setCustomerData(data)
      } else if (vehicleId) {
        setLoading(true)
        setCustomerData(undefined)
        setVehicleData((prev) => (prev?.vehicle.id === vehicleId ? prev : undefined))
        const data = await fetchVehicleDossier(vehicleId)
        if (active()) setVehicleData(data)
      } else {
        setCustomerData(undefined)
        setVehicleData(undefined)
      }
    }
    void load()
      .catch((e: Error) => {
        if (active()) setError(e.message)
      })
      .finally(() => {
        if (active()) setLoading(false)
      })
    return requests.invalidate
  }, [customerId, vehicleId, revision, urlTick, requests])

  async function runSearch(e: React.FormEvent) {
    e.preventDefault()
    const q = query.trim()
    if (!q) return
    const active = requests.begin()
    setLoading(true)
    setError("")
    try {
      const res = await searchDossier(q)
      if (active()) {
        if (customerId || vehicleId) backToSearch()
        setSearchResult(res)
      }
    } catch (err) {
      if (active()) setError(err instanceof Error ? err.message : "Ошибка поиска")
    } finally {
      if (active()) setLoading(false)
    }
  }

  const reload = () => setRevision((n) => n + 1)

  return (
    <div className="flex flex-col gap-4">
      <ProcessingToolbar actions={(customerId || vehicleId) && (
        <Button type="button" size="sm" variant="outline" disabled={loading} onClick={reload}>
          <RefreshCw data-icon="inline-start" />Обновить
        </Button>
      )}>
        {(customerId || vehicleId) && (
          <Button type="button" variant="outline" onClick={backToSearch}>
            <ArrowLeft data-icon="inline-start" />К поиску
          </Button>
        )}
        <form className="flex max-w-full flex-wrap items-center gap-2" onSubmit={(e) => void runSearch(e)}>
          <Input
            className="w-96 max-w-full"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            aria-label="Поиск клиента или автомобиля"
            placeholder="Клиент, телефон, ИНН, госномер или VIN"
          />
          <Button type="submit" variant="outline" disabled={loading || !query.trim()}>
            <Search data-icon="inline-start" />Найти
          </Button>
        </form>
      </ProcessingToolbar>

      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}

      {loading && !customerData && !vehicleData && <Skeleton className="h-32 w-full" />}

      {!loading && !customerId && !vehicleId && (
        <SearchPanel result={searchResult} onOpenCustomer={openCustomer} onOpenVehicle={openVehicle} />
      )}

      {customerData && (
        <CustomerDossierView
          key={customerData.profile.id}
          data={customerData}
          canTrustee={can("save_trustee")}
          canDocument={can("save_vehicle_document")}
          canEquipment={can("save_equipment")}
          canNextService={can("set_next_service")}
          canReminders={canReminders}
          onOpenVehicle={openVehicle}
          onReload={reload}
        />
      )}

      {vehicleData && (
        <VehicleDossierView
          key={vehicleData.vehicle.id}
          data={vehicleData}
          canTrustee={can("save_trustee")}
          canDocument={can("save_vehicle_document")}
          canEquipment={can("save_equipment")}
          canNextService={can("set_next_service")}
          canReminders={canReminders}
          canCompleteService={canCompleteService}
          onOpenCustomer={openCustomer}
          onReload={reload}
        />
      )}
    </div>
  )
}

function SearchPanel({
  result,
  onOpenCustomer,
  onOpenVehicle,
}: {
  result?: DossierSearchResult
  onOpenCustomer: (id: string) => void
  onOpenVehicle: (id: string) => void
}) {
  if (!result) {
    return (
      <Empty>
        <EmptyHeader>
          <EmptyTitle>Единое досье клиента и автомобиля</EmptyTitle>
          <EmptyDescription>
            Введите имя, телефон, ИНН клиента либо госномер или VIN автомобиля. Поиск работает в обе стороны.
          </EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  }
  if (!result.customers.length && !result.vehicles.length) {
    return (
      <Empty>
        <EmptyHeader>
          <EmptyTitle>Ничего не найдено</EmptyTitle>
          <EmptyDescription>Проверьте запрос или попробуйте фрагмент VIN, госномера либо телефона.</EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  }
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <UserRound className="h-4 w-4" />Клиенты ({result.customers.length})
          </CardTitle>
        </CardHeader>
        <CardContent>
          {result.customers.length ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Клиент</TableHead>
                  <TableHead>Контакты</TableHead>
                  <TableHead>Автомобиль</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {result.customers.map((c) => (
                  <TableRow key={c.id} className="cursor-pointer" onClick={() => onOpenCustomer(c.id)}>
                    <TableCell>
                      <Button variant="link" className="h-auto p-0 font-medium">{c.name}</Button>
                      {c.code && <p className="text-xs text-muted-foreground">{c.code}{c.inn ? ` · ИНН ${c.inn}` : ""}</p>}
                    </TableCell>
                    <TableCell className="text-sm">{[c.phone, c.email].filter(Boolean).join(" · ") || "—"}</TableCell>
                    <TableCell className="text-sm">{c.matchedCar || "—"}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : (
            <p className="text-sm text-muted-foreground">Клиенты не найдены</p>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <Car className="h-4 w-4" />Автомобили ({result.vehicles.length})
          </CardTitle>
        </CardHeader>
        <CardContent>
          {result.vehicles.length ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Автомобиль</TableHead>
                  <TableHead>Госномер / VIN</TableHead>
                  <TableHead>Владелец</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {result.vehicles.map((v) => (
                  <TableRow key={v.id} className="cursor-pointer" onClick={() => onOpenVehicle(v.id)}>
                    <TableCell>
                      <Button variant="link" className="h-auto p-0 font-medium">{v.name}</Button>
                    </TableCell>
                    <TableCell className="text-sm">
                      <div>{v.plate || "—"}</div>
                      {v.vin && <div className="font-mono text-xs text-muted-foreground">{v.vin}</div>}
                    </TableCell>
                    <TableCell className="text-sm">
                      {v.ownerId ? (
                        <Button
                          variant="link"
                          className="h-auto p-0"
                          onClick={(e) => {
                            e.stopPropagation()
                            onOpenCustomer(v.ownerId!)
                          }}
                        >
                          {v.ownerName || "Открыть"}
                        </Button>
                      ) : "—"}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : (
            <p className="text-sm text-muted-foreground">Автомобили не найдены</p>
          )}
        </CardContent>
      </Card>
    </div>
  )
}

function CustomerDossierView({
  data,
  canTrustee,
  canDocument,
  canEquipment,
  canNextService,
  canReminders,
  onOpenVehicle,
  onReload,
}: {
  data: CustomerDossier
  canTrustee: boolean
  canDocument: boolean
  canEquipment: boolean
  canNextService: boolean
  canReminders: boolean
  onOpenVehicle: (id: string) => void
  onReload: () => void
}) {
  const [trusteeModal, setTrusteeModal] = useState<{ open: boolean; item?: Trustee }>({ open: false })
  const [docModal, setDocModal] = useState<{ open: boolean; item?: VehicleDocument }>({ open: false })
  const [eqModal, setEqModal] = useState<{ open: boolean; item?: InstalledEquipment }>({ open: false })
  const [nextServiceCar, setNextServiceCar] = useState<VehicleSummary>()

  const { profile } = data

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader className="flex flex-row flex-wrap items-start justify-between gap-3">
          <div>
            <CardTitle className="text-xl">{profile.name}</CardTitle>
            <CardDescription>
              {[profile.code, profile.inn && `ИНН ${profile.inn}`, profile.phone, profile.email, profile.contactPerson]
                .filter(Boolean)
                .join(" · ") || "Карточка клиента"}
            </CardDescription>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button asChild size="sm" variant="outline">
              <Link href={`/catalogs/counterparties/${profile.id}`}>Карточка контрагента</Link>
            </Button>
            {data.schedulingEnabled && (
              <Button asChild size="sm" variant="outline">
                <Link href={`/processings/${SERVICE_APPOINTMENTS_KEY}`}>
                  <CalendarClock data-icon="inline-start" />Запись в сервис
                </Link>
              </Button>
            )}
            {data.serviceEnabled && canReminders && (
              <Button asChild size="sm" variant="outline">
                <Link href={`/processings/${SERVICE_REMINDERS_KEY}?customerId=${profile.id}`}>
                  <BellRing data-icon="inline-start" />Напоминания
                </Link>
              </Button>
            )}
          </div>
        </CardHeader>
      </Card>

      <Tabs defaultValue="vehicles" className="w-full">
        <TabsList className="flex flex-wrap">
          <TabsTrigger value="vehicles">Машины ({data.vehicles.length})</TabsTrigger>
          <TabsTrigger value="trustees">Доверенные лица ({data.trustees.length})</TabsTrigger>
          <TabsTrigger value="assets">Документы и оборудование ({data.vehicleDocuments.length + data.equipment.length})</TabsTrigger>
          <TabsTrigger value="works">История работ ({data.workHistory.length})</TabsTrigger>
          <TabsTrigger value="docs">Документы и обращения ({data.documents.length + data.interactions.length})</TabsTrigger>
          <TabsTrigger value="settlements">Договоры и расчёты ({data.settlements.length})</TabsTrigger>
        </TabsList>

        <TabsContent value="vehicles" className="mt-4">
          {data.vehicles.length ? (
            <div className="grid gap-3 md:grid-cols-2">
              {data.vehicles.map((v) => (
                <Card key={v.id}>
                  <CardHeader className="pb-2">
                    <div className="flex items-start justify-between gap-2">
                      <div>
                        <CardTitle className="text-base">{v.name}</CardTitle>
                        <CardDescription>
                          {[v.plate, v.vin, v.year ? `${v.year} г.` : ""].filter(Boolean).join(" · ") || v.code}
                        </CardDescription>
                      </div>
                      <Button size="sm" variant="outline" onClick={() => onOpenVehicle(v.id)}>
                        Досье авто
                      </Button>
                    </div>
                  </CardHeader>
                  <CardContent className="flex flex-col gap-2 text-sm">
                    <div>
                      {[v.make, v.model, v.trim, v.color].filter(Boolean).join(" · ")}
                      {v.mileage > 0 && ` · Пробег ${v.mileage.toLocaleString("ru-RU")} км`}
                    </div>
                    <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                      <span>
                        Следующее ТО:{" "}
                        {v.nextServiceDate || v.nextServiceMileage
                          ? [
                              v.nextServiceDate && formatShortDate(v.nextServiceDate),
                              v.nextServiceMileage > 0 && `${v.nextServiceMileage.toLocaleString("ru-RU")} км`,
                            ]
                              .filter(Boolean)
                              .join(" / ")
                          : "не задано"}
                      </span>
                      {v.warrantyUntil && <span>· Гарантия до {formatShortDate(v.warrantyUntil)}</span>}
                    </div>
                    {v.nextServiceNote && <p className="text-xs text-muted-foreground">{v.nextServiceNote}</p>}
                    <div className="flex flex-wrap gap-2 pt-1">
                      {canNextService && (
                        <Button size="sm" variant="outline" onClick={() => setNextServiceCar(v)}>
                          Следующее ТО
                        </Button>
                      )}
                      {data.serviceEnabled && (
                        <Button asChild size="sm" variant="outline">
                          <Link href={`/documents/work-orders/new?draft=${v.id}`}>Новый заезд</Link>
                        </Button>
                      )}
                      {data.serviceEnabled && canReminders && (
                        <Button asChild size="sm" variant="ghost">
                          <Link href={`/processings/${SERVICE_REMINDERS_KEY}?vehicleId=${v.id}`}>Напоминания</Link>
                        </Button>
                      )}
                      <Button asChild size="sm" variant="ghost">
                        <Link href={`/catalogs/vehicles/${v.id}`}>Карточка</Link>
                      </Button>
                    </div>
                  </CardContent>
                </Card>
              ))}
            </div>
          ) : (
            <p className="text-sm text-muted-foreground">За клиентом пока не закреплены автомобили.</p>
          )}
        </TabsContent>

        <TabsContent value="trustees" className="mt-4 flex flex-col gap-3">
          {canTrustee && (
            <div>
              <Button size="sm" onClick={() => setTrusteeModal({ open: true })}>
                <Plus data-icon="inline-start" />Добавить доверенное лицо
              </Button>
            </div>
          )}
          <TrusteesTable
            items={data.trustees}
            canEdit={canTrustee}
            onEdit={(item) => setTrusteeModal({ open: true, item })}
          />
        </TabsContent>

        <TabsContent value="assets" className="mt-4 flex flex-col gap-6">
          <section className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-2">
              <h3 className="font-semibold">Документы автомобилей</h3>
              {canDocument && data.vehicles.length > 0 && (
                <Button size="sm" variant="outline" onClick={() => setDocModal({ open: true })}>
                  <Plus data-icon="inline-start" />Добавить документ
                </Button>
              )}
            </div>
            <VehicleDocumentsTable
              items={data.vehicleDocuments}
              canEdit={canDocument}
              onEdit={(item) => setDocModal({ open: true, item })}
            />
          </section>

          <section className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-2">
              <h3 className="font-semibold">Установленное оборудование</h3>
              {canEquipment && data.vehicles.length > 0 && (
                <Button size="sm" variant="outline" onClick={() => setEqModal({ open: true })}>
                  <Plus data-icon="inline-start" />Добавить оборудование
                </Button>
              )}
            </div>
            <EquipmentTable
              items={data.equipment}
              canEdit={canEquipment}
              onEdit={(item) => setEqModal({ open: true, item })}
            />
          </section>
        </TabsContent>

        <TabsContent value="works" className="mt-4 flex flex-col gap-6">
          <WorkHistoryList visits={data.workHistory} />
          {data.recommendations.length > 0 && (
            <section className="flex flex-col gap-2">
              <h3 className="font-semibold">Рекомендации по автомобилям</h3>
              <RecommendationsTable items={data.recommendations} />
            </section>
          )}
        </TabsContent>

        <TabsContent value="docs" className="mt-4 flex flex-col gap-6">
          {data.contacts.length > 0 && (
            <section className="flex flex-col gap-2">
              <h3 className="font-semibold">Контакты и согласия на рассылку</h3>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Контакт</TableHead>
                    <TableHead>Телефон / Почта</TableHead>
                    <TableHead>Предпочтение</TableHead>
                    <TableHead>Звонки / SMS / Почта</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {data.contacts.map((c) => (
                    <TableRow key={c.id}>
                      <TableCell>
                        {c.principal ? profile.name : c.name}
                        {c.organization && <div className="text-xs text-muted-foreground">{c.organization}</div>}
                      </TableCell>
                      <TableCell>{[c.phone, c.email].filter(Boolean).join(" · ") || "—"}</TableCell>
                      <TableCell>{CHANNEL_LABELS[c.preferred] || "Не указано"}</TableCell>
                      <TableCell className="text-xs">
                        {CONSENT_LABELS[c.phoneConsent] || "Нет разрешения"} ·{" "}
                        {CONSENT_LABELS[c.smsConsent] || "Нет разрешения"} ·{" "}
                        {CONSENT_LABELS[c.emailConsent] || "Нет разрешения"}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </section>
          )}

          <section className="flex flex-col gap-2">
            <h3 className="font-semibold">Обращения клиента ({data.interactions.length})</h3>
            {data.interactions.length ? (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Дата</TableHead>
                    <TableHead>Канал</TableHead>
                    <TableHead>Суть</TableHead>
                    <TableHead>Состояние</TableHead>
                    <TableHead>Заявка</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {data.interactions.map((ev) => (
                    <TableRow key={ev.id}>
                      <TableCell>
                        <Link className="underline underline-offset-4" href={`/processings/customer_events?event=${ev.id}`}>
                          {formatDateTime(ev.createdAt)}
                        </Link>
                      </TableCell>
                      <TableCell>{CHANNEL_LABELS[ev.channel] || ev.channel}</TableCell>
                      <TableCell>{ev.subject || ev.goal || "—"}</TableCell>
                      <TableCell>
                        <Badge variant="secondary">{INTERACTION_STATE_LABELS[ev.state] || ev.state}</Badge>
                      </TableCell>
                      <TableCell>
                        {ev.repairRequestId ? (
                          <Link className="underline underline-offset-4" href={`/documents/repair-requests/${ev.repairRequestId}`}>
                            № {ev.repairRequest}
                          </Link>
                        ) : "—"}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            ) : (
              <p className="text-sm text-muted-foreground">Обращений нет</p>
            )}
          </section>

          <section className="flex flex-col gap-2">
            <h3 className="font-semibold">Учётные документы ({data.documents.length})</h3>
            {data.documents.length ? (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Документ</TableHead>
                    <TableHead>Дата</TableHead>
                    <TableHead>Статус</TableHead>
                    <TableHead className="text-right">Сумма</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {data.documents.map((doc) => (
                    <TableRow key={doc.kind + doc.id}>
                      <TableCell>
                        <Link className="underline underline-offset-4" href={doc.url}>
                          {doc.kindLabel} {doc.number ? `№ ${doc.number}` : ""}
                        </Link>
                      </TableCell>
                      <TableCell>{formatDateTime(doc.date)}</TableCell>
                      <TableCell>{doc.status || "—"}</TableCell>
                      <TableCell className="text-right tabular-nums">
                        {doc.totalAmount ? formatMoneyMinor(doc.totalAmount, doc.currency) : "—"}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            ) : (
              <p className="text-sm text-muted-foreground">Документов нет</p>
            )}
          </section>
        </TabsContent>

        <TabsContent value="settlements" className="mt-4 flex flex-col gap-6">
          <section className="flex flex-col gap-2">
            <h3 className="font-semibold">Расчёты с клиентом</h3>
            {data.settlements.length ? (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Организация</TableHead>
                    <TableHead>Договор</TableHead>
                    <TableHead>Тип</TableHead>
                    <TableHead className="text-right">Остаток</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {data.settlements.map((s, idx) => (
                    <TableRow key={`${s.organizationId}-${s.contractId ?? ""}-${s.kind}-${idx}`}>
                      <TableCell>{s.organization}</TableCell>
                      <TableCell>{s.contract || "Без договора"}</TableCell>
                      <TableCell>{s.kind === "advance" ? "Аванс" : "Долг"}</TableCell>
                      <TableCell className="text-right tabular-nums">{formatMoneyMinor(s.amount, s.currency)}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            ) : (
              <p className="text-sm text-muted-foreground">Открытых расчётов нет</p>
            )}
          </section>

          <section className="flex flex-col gap-2">
            <h3 className="font-semibold">Договоры ({data.contracts.length})</h3>
            {data.contracts.length ? (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Код</TableHead>
                    <TableHead>Наименование</TableHead>
                    <TableHead>Валюта</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {data.contracts.map((c) => (
                    <TableRow key={c.id}>
                      <TableCell>{c.code || "—"}</TableCell>
                      <TableCell>
                        <Link className="underline underline-offset-4" href={`/catalogs/contracts/${c.id}`}>{c.name}</Link>
                      </TableCell>
                      <TableCell>{c.currency || "—"}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            ) : (
              <p className="text-sm text-muted-foreground">Договоров нет</p>
            )}
          </section>
        </TabsContent>
      </Tabs>

      {trusteeModal.open && (
        <TrusteeDialog
          open
          onOpenChange={(open) => setTrusteeModal({ open })}
          customerId={profile.id}
          vehicles={data.vehicles}
          initial={trusteeModal.item}
          onSaved={onReload}
        />
      )}
      {docModal.open && (
        <VehicleDocumentDialog
          open
          onOpenChange={(open) => setDocModal({ open })}
          vehicles={data.vehicles}
          initial={docModal.item}
          onSaved={onReload}
        />
      )}
      {eqModal.open && (
        <EquipmentDialog
          open
          onOpenChange={(open) => setEqModal({ open })}
          vehicles={data.vehicles}
          initial={eqModal.item}
          onSaved={onReload}
        />
      )}
      {nextServiceCar && (
        <NextServiceDialog
          open
          onOpenChange={(open) => { if (!open) setNextServiceCar(undefined) }}
          vehicle={nextServiceCar}
          onSaved={onReload}
        />
      )}
    </div>
  )
}

function VehicleDossierView({
  data,
  canTrustee,
  canDocument,
  canEquipment,
  canNextService,
  canReminders,
  canCompleteService,
  onOpenCustomer,
  onReload,
}: {
  data: VehicleDossier
  canTrustee: boolean
  canDocument: boolean
  canEquipment: boolean
  canNextService: boolean
  canReminders: boolean
  canCompleteService: boolean
  onOpenCustomer: (id: string) => void
  onReload: () => void
}) {
  const [trusteeModal, setTrusteeModal] = useState<{ open: boolean; item?: Trustee }>({ open: false })
  const [docModal, setDocModal] = useState<{ open: boolean; item?: VehicleDocument }>({ open: false })
  const [eqModal, setEqModal] = useState<{ open: boolean; item?: InstalledEquipment }>({ open: false })
  const [nextServiceOpen, setNextServiceOpen] = useState(false)
  const [completeServiceOpen, setCompleteServiceOpen] = useState(false)
  const { vehicle: v, owner } = data

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader className="flex flex-row flex-wrap items-start justify-between gap-3">
          <div>
            <CardTitle className="text-xl">{v.name}</CardTitle>
            <CardDescription>
              {[v.plate, v.vin, v.make, v.model, v.trim, v.year ? `${v.year} г.` : "", v.mileage ? `${v.mileage.toLocaleString("ru-RU")} км` : ""]
                .filter(Boolean)
                .join(" · ")}
            </CardDescription>
          </div>
          <div className="flex flex-wrap gap-2">
            {owner && (
              <Button size="sm" variant="outline" onClick={() => onOpenCustomer(owner.id)}>
                <UserRound data-icon="inline-start" />Владелец: {owner.name}
              </Button>
            )}
            {canNextService && (
              <Button size="sm" variant="outline" onClick={() => setNextServiceOpen(true)}>
                <Wrench data-icon="inline-start" />Следующее ТО
              </Button>
            )}
            {data.serviceEnabled && canCompleteService && (
              <Button size="sm" variant="outline" onClick={() => setCompleteServiceOpen(true)}>
                <CheckCircle2 data-icon="inline-start" />Отметить ТО
              </Button>
            )}
            {data.serviceEnabled && canReminders && (
              <Button asChild size="sm" variant="outline">
                <Link href={`/processings/${SERVICE_REMINDERS_KEY}?vehicleId=${v.id}`}>
                  <BellRing data-icon="inline-start" />Напоминания
                </Link>
              </Button>
            )}
            {data.serviceEnabled && (
              <Button asChild size="sm" variant="outline">
                <Link href={`/documents/work-orders/new?draft=${v.id}`}>Новый заезд</Link>
              </Button>
            )}
            <Button asChild size="sm" variant="ghost">
              <Link href={`/catalogs/vehicles/${v.id}`}>Карточка авто</Link>
            </Button>
          </div>
        </CardHeader>
        <CardContent className="flex flex-wrap gap-6 text-sm">
          <div>
            <span className="text-muted-foreground">Следующее ТО: </span>
            <strong>
              {v.nextServiceDate || v.nextServiceMileage
                ? [
                    v.nextServiceDate && formatShortDate(v.nextServiceDate),
                    v.nextServiceMileage > 0 && `${v.nextServiceMileage.toLocaleString("ru-RU")} км`,
                  ]
                    .filter(Boolean)
                    .join(" / ")
                : "не задано"}
            </strong>
            {v.nextServiceNote && <span className="text-muted-foreground"> · {v.nextServiceNote}</span>}
          </div>
          {v.warrantyUntil && (
            <div>
              <span className="text-muted-foreground">Гарантия до: </span>
              <strong>{formatShortDate(v.warrantyUntil)}</strong>
            </div>
          )}
        </CardContent>
      </Card>

      <Tabs defaultValue="works" className="w-full">
        <TabsList className="flex flex-wrap">
          <TabsTrigger value="works">История работ ({data.workHistory.length})</TabsTrigger>
          <TabsTrigger value="recommendations">Рекомендации ({data.recommendations.length})</TabsTrigger>
          <TabsTrigger value="assets">Документы и оборудование ({data.documents.length + data.equipment.length})</TabsTrigger>
          <TabsTrigger value="trustees">Доверенные лица ({data.trustees.length})</TabsTrigger>
          <TabsTrigger value="history">История пробега и номеров ({data.history.length})</TabsTrigger>
        </TabsList>

        <TabsContent value="works" className="mt-4">
          <WorkHistoryList visits={data.workHistory} />
        </TabsContent>

        <TabsContent value="recommendations" className="mt-4">
          <RecommendationsTable items={data.recommendations} />
        </TabsContent>

        <TabsContent value="assets" className="mt-4 flex flex-col gap-6">
          <section className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-2">
              <h3 className="font-semibold">Документы автомобиля</h3>
              {canDocument && (
                <Button size="sm" variant="outline" onClick={() => setDocModal({ open: true })}>
                  <Plus data-icon="inline-start" />Добавить документ
                </Button>
              )}
            </div>
            <VehicleDocumentsTable
              items={data.documents}
              canEdit={canDocument}
              onEdit={(item) => setDocModal({ open: true, item })}
            />
          </section>

          <section className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-2">
              <h3 className="font-semibold">Установленное оборудование</h3>
              {canEquipment && (
                <Button size="sm" variant="outline" onClick={() => setEqModal({ open: true })}>
                  <Plus data-icon="inline-start" />Добавить оборудование
                </Button>
              )}
            </div>
            <EquipmentTable
              items={data.equipment}
              canEdit={canEquipment}
              onEdit={(item) => setEqModal({ open: true, item })}
            />
          </section>
        </TabsContent>

        <TabsContent value="trustees" className="mt-4 flex flex-col gap-3">
          {canTrustee && owner && (
            <div>
              <Button size="sm" onClick={() => setTrusteeModal({ open: true })}>
                <Plus data-icon="inline-start" />Добавить доверенное лицо
              </Button>
            </div>
          )}
          <TrusteesTable
            items={data.trustees}
            canEdit={canTrustee && Boolean(owner)}
            onEdit={(item) => setTrusteeModal({ open: true, item })}
          />
        </TabsContent>

        <TabsContent value="history" className="mt-4">
          {data.history.length ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Дата</TableHead>
                  <TableHead>Госномер</TableHead>
                  <TableHead>Пробег, км</TableHead>
                  <TableHead>Владелец</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.history.map((h, i) => (
                  <TableRow key={h.period + i}>
                    <TableCell>{formatDateTime(h.period)}</TableCell>
                    <TableCell>{h.plate || "—"}</TableCell>
                    <TableCell className="tabular-nums">{h.mileage ? h.mileage.toLocaleString("ru-RU") : "—"}</TableCell>
                    <TableCell>
                      {h.previousOwner ? (
                        <Badge variant="outline">Предыдущий владелец</Badge>
                      ) : h.proprietor || "—"}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : (
            <p className="text-sm text-muted-foreground">История изменений пуста</p>
          )}
        </TabsContent>
      </Tabs>

      {trusteeModal.open && owner && (
        <TrusteeDialog
          open
          onOpenChange={(open) => setTrusteeModal({ open })}
          customerId={owner.id}
          vehicles={[v]}
          initial={trusteeModal.item}
          onSaved={onReload}
        />
      )}
      {docModal.open && (
        <VehicleDocumentDialog
          open
          onOpenChange={(open) => setDocModal({ open })}
          vehicles={[v]}
          defaultVehicleId={v.id}
          initial={docModal.item}
          onSaved={onReload}
        />
      )}
      {eqModal.open && (
        <EquipmentDialog
          open
          onOpenChange={(open) => setEqModal({ open })}
          vehicles={[v]}
          defaultVehicleId={v.id}
          initial={eqModal.item}
          onSaved={onReload}
        />
      )}
      {nextServiceOpen && (
        <NextServiceDialog
          open
          onOpenChange={setNextServiceOpen}
          vehicle={v}
          onSaved={onReload}
        />
      )}
      {completeServiceOpen && (
        <CompleteServiceDialog
          open
          onOpenChange={setCompleteServiceOpen}
          vehicle={v}
          onSaved={onReload}
        />
      )}
    </div>
  )
}

function WorkHistoryList({ visits }: { visits: WorkVisit[] }) {
  if (!visits.length) {
    return <p className="text-sm text-muted-foreground">История работ пока пуста.</p>
  }
  return (
    <div className="flex flex-col gap-3">
      {visits.map((visit, idx) => (
        <Card key={visit.orderId ?? `${visit.vehicleId}-${visit.date}-${idx}`}>
          <CardHeader className="pb-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-2">
                <CardTitle className="text-base">
                  {visit.orderId ? (
                    <Link className="underline underline-offset-4" href={`/documents/work-orders/${visit.orderId}`}>
                      Заказ-наряд № {visit.number}
                    </Link>
                  ) : (
                    <span>Ремонт от {formatShortDate(visit.date)}</span>
                  )}
                </CardTitle>
                {visit.previousOwner && (
                  <Badge variant="outline">
                    <ShieldAlert className="mr-1 h-3 w-3" />
                    Предыдущий владелец · без контактов и расчётов
                  </Badge>
                )}
                {visit.state && <Badge variant="secondary">{visit.state}</Badge>}
              </div>
              {!visit.previousOwner && visit.totalAmount && (
                <strong className="text-sm tabular-nums">{formatMoneyMinor(visit.totalAmount, visit.currency)}</strong>
              )}
            </div>
            <CardDescription>
              {[
                formatDateTime(visit.date),
                visit.vehicleName,
                visit.mileage > 0 && `Пробег ${visit.mileage.toLocaleString("ru-RU")} км`,
                visit.repairKind,
              ]
                .filter(Boolean)
                .join(" · ")}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-2 text-sm">
            {visit.works.length > 0 && (
              <div>
                <p className="mb-1 text-xs font-medium text-muted-foreground">Работы</p>
                <ul className="list-disc pl-5">
                  {visit.works.map((w, i) => (
                    <li key={w.itemId + i}>
                      {w.itemName || "Работа"} — {w.quantity} {w.unit}
                      {!visit.previousOwner && w.total ? ` (${formatMoneyMinor(w.total, visit.currency)})` : ""}
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {visit.parts.length > 0 && (
              <div>
                <p className="mb-1 text-xs font-medium text-muted-foreground">Запчасти и материалы</p>
                <ul className="list-disc pl-5">
                  {visit.parts.map((p, i) => (
                    <li key={p.itemId + i}>
                      {p.itemName || "Деталь"} — {p.quantity} {p.unit}
                      {p.role === "material" ? " (материал)" : ""}
                      {!visit.previousOwner && p.total ? ` (${formatMoneyMinor(p.total, visit.currency)})` : ""}
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </CardContent>
        </Card>
      ))}
    </div>
  )
}

function TrusteesTable({
  items,
  canEdit,
  onEdit,
}: {
  items: Trustee[]
  canEdit: boolean
  onEdit: (item: Trustee) => void
}) {
  if (!items.length) return <p className="text-sm text-muted-foreground">Доверенных лиц нет.</p>
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>ФИО</TableHead>
          <TableHead>Контакты</TableHead>
          <TableHead>Основание / срок</TableHead>
          <TableHead>Автомобиль</TableHead>
          <TableHead>Статус</TableHead>
          {canEdit && <TableHead />}
        </TableRow>
      </TableHeader>
      <TableBody>
        {items.map((t) => (
          <TableRow key={t.id}>
            <TableCell>
              <div className="font-medium">{t.fullName}</div>
              {t.relation && <div className="text-xs text-muted-foreground">{t.relation}</div>}
            </TableCell>
            <TableCell className="text-sm">{[t.phone, t.email].filter(Boolean).join(" · ") || "—"}</TableCell>
            <TableCell className="text-sm">
              <div>{t.authorityDoc || "—"}</div>
              {(t.validFrom || t.validUntil) && (
                <div className="text-xs text-muted-foreground">
                  {t.validFrom ? `с ${formatShortDate(t.validFrom)}` : ""}{" "}
                  {t.validUntil ? `по ${formatShortDate(t.validUntil)}` : ""}
                </div>
              )}
            </TableCell>
            <TableCell className="text-sm">{t.vehicleName || "Все автомобили"}</TableCell>
            <TableCell>
              <Badge variant={t.active ? "secondary" : "outline"}>{t.active ? "Действует" : "Неактивно"}</Badge>
            </TableCell>
            {canEdit && (
              <TableCell className="text-right">
                <Button size="sm" variant="ghost" onClick={() => onEdit(t)}>Изменить</Button>
              </TableCell>
            )}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function VehicleDocumentsTable({
  items,
  canEdit,
  onEdit,
}: {
  items: VehicleDocument[]
  canEdit: boolean
  onEdit: (item: VehicleDocument) => void
}) {
  if (!items.length) return <p className="text-sm text-muted-foreground">Документов автомобиля нет.</p>
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Вид</TableHead>
          <TableHead>Номер</TableHead>
          <TableHead>Автомобиль</TableHead>
          <TableHead>Срок</TableHead>
          <TableHead>Статус</TableHead>
          {canEdit && <TableHead />}
        </TableRow>
      </TableHeader>
      <TableBody>
        {items.map((d) => (
          <TableRow key={d.id}>
            <TableCell>{d.kindLabel || d.kind}</TableCell>
            <TableCell>
              <div className="font-medium">{d.number}</div>
              {d.issuer && <div className="text-xs text-muted-foreground">{d.issuer}</div>}
            </TableCell>
            <TableCell>{d.vehicleName || "—"}</TableCell>
            <TableCell className="text-sm">
              {d.issuedAt ? `от ${formatShortDate(d.issuedAt)}` : ""}{" "}
              {d.validUntil ? `до ${formatShortDate(d.validUntil)}` : ""}
              {!d.issuedAt && !d.validUntil ? "—" : ""}
            </TableCell>
            <TableCell>
              <Badge variant={d.active ? "secondary" : "outline"}>{d.active ? "Действует" : "Архив"}</Badge>
            </TableCell>
            {canEdit && (
              <TableCell className="text-right">
                <Button size="sm" variant="ghost" onClick={() => onEdit(d)}>Изменить</Button>
              </TableCell>
            )}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function EquipmentTable({
  items,
  canEdit,
  onEdit,
}: {
  items: InstalledEquipment[]
  canEdit: boolean
  onEdit: (item: InstalledEquipment) => void
}) {
  if (!items.length) return <p className="text-sm text-muted-foreground">Дополнительного оборудования нет.</p>
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Оборудование</TableHead>
          <TableHead>Серийный номер</TableHead>
          <TableHead>Автомобиль</TableHead>
          <TableHead>Установка / гарантия</TableHead>
          <TableHead>Статус</TableHead>
          {canEdit && <TableHead />}
        </TableRow>
      </TableHeader>
      <TableBody>
        {items.map((e) => (
          <TableRow key={e.id}>
            <TableCell>
              <div className="font-medium">{e.name}</div>
              {e.category && <div className="text-xs text-muted-foreground">{e.category}</div>}
            </TableCell>
            <TableCell className="font-mono text-xs">{e.serialNumber || "—"}</TableCell>
            <TableCell>{e.vehicleName || "—"}</TableCell>
            <TableCell className="text-sm">
              {e.installedAt ? formatShortDate(e.installedAt) : "—"}
              {e.warrantyUntil ? ` · до ${formatShortDate(e.warrantyUntil)}` : ""}
            </TableCell>
            <TableCell>
              <Badge variant={e.active ? "secondary" : "outline"}>{e.active ? "Установлено" : "Демонтировано"}</Badge>
            </TableCell>
            {canEdit && (
              <TableCell className="text-right">
                <Button size="sm" variant="ghost" onClick={() => onEdit(e)}>Изменить</Button>
              </TableCell>
            )}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function RecommendationsTable({ items }: { items: CustomerDossier["recommendations"] }) {
  if (!items.length) return <p className="text-sm text-muted-foreground">Рекомендаций нет.</p>
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Работа</TableHead>
          <TableHead>Автомобиль</TableHead>
          <TableHead>Состояние</TableHead>
          <TableHead>Дата</TableHead>
          <TableHead>Источник</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {items.map((r) => (
          <TableRow key={r.id}>
            <TableCell>
              <div className="font-medium">{r.item || r.description}</div>
              {r.item && r.description && <div className="text-xs text-muted-foreground">{r.description}</div>}
            </TableCell>
            <TableCell>{r.vehicle?.label || "—"}</TableCell>
            <TableCell>
              <Badge variant={r.urgent ? "destructive" : "secondary"}>{r.stateLabel}</Badge>
            </TableCell>
            <TableCell>{r.since ? formatShortDate(r.since) : "—"}</TableCell>
            <TableCell>
              {r.source.url ? (
                <Link className="underline underline-offset-4" href={r.source.url}>{r.source.label}</Link>
              ) : r.source.label}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

export { CLIENT_DOSSIER_KEY }
