package content

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/repair_reason"
	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	service "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/appointment_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/reminder_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/price_type_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/vat_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

func registerRepairRequests(reg *registry.Registry, visit func(*work_order.WorkOrder) *service.Reception, reminders *ReminderEngine) (*requestDocuments, requestAcceptor) {
	registerChoices(request.Decisions)
	registerChoices(request.SourceNames)
	reg.RegisterCatalog(registry.Catalog[repair_reason.RepairReason](registry.Presentation{
		Singular: "Причина обращения", Plural: "Причины обращения", NewLabel: "Новая причина обращения", Genitive: "причину обращения", GenitivePlural: "причин обращения", Description: "Типовые обращения клиентов в автосервис.",
	}).Option(AutoService))
	prices := price_type_repo.Reader{}
	pricer := func() pricing.LinePricer {
		return partPrices{pricing.RegisterPrices{Types: price_type_repo.Reader{ReadOnly: true}}}
	}
	sources := request.Sources{Items: item_repo.Reader{}, Prices: prices, Taxes: vat_repo.Reader{}, Pricer: pricer(), Rules: vehicle_repo.Reader{}}
	hold := registry.HoldOption(reg, AutoService)
	// growing refuses to change the estimate of a finished visit. While the work
	// order is open, further work can be offered.
	growing := func(ctx context.Context, r *request.RepairRequest) (*vehicle_repo.Order, error) {
		order, err := vehicle_repo.OrderOf(ctx, r)
		if err != nil {
			return nil, err
		}
		if order.Linked(r) && !order.Open() {
			return nil, apperror.NewConflict("Работы по заказ-наряду № " + order.Number + " завершены. Верните его в работу или создайте копию заявки")
		}
		return order, nil
	}
	unlinked := func(ctx context.Context, r *request.RepairRequest) error {
		order, err := vehicle_repo.OrderForRequest(ctx, r.ID)
		if err != nil {
			return err
		}
		if !id.IsNil(order) {
			return apperror.NewConflict("По заявке уже оформлен заказ-наряд, поэтому удалить её нельзя")
		}
		return nil
	}
	// booked keeps a request that a visit is booked for: a mark while the visit
	// is open, the deletion while any booking names it.
	booked := func(ctx context.Context, r *request.RepairRequest, open bool) error {
		number, found, err := appointment_repo.RequestBooked(ctx, r.ID)
		if open && err == nil {
			number, found, err = appointment_repo.ActiveVisit(ctx, appointment_repo.LinkRequest, r.ID, id.Nil())
		}
		if err != nil || !found {
			return err
		}
		return apperror.NewConflict("По заявке есть запись в сервис № " + number + ". Отмените запись или удалите её")
	}
	docs := registry.Document[request.RepairRequest](registry.Presentation{
		Singular: "Заявка на ремонт", Plural: "Заявки на ремонт", NewLabel: "Новая заявка на ремонт", Genitive: "заявку на ремонт", GenitivePlural: "заявок на ремонт",
		Description: "Запишите жалобу или выберите типовую причину. Если причин несколько, укажите их коды у работ и деталей.",
	}).Option(AutoService).Print(printforms.Offer, printforms.OfferForm).
		PickColumns("lines", "item", trade.SalePickColumns(prices, pricer, request.Definition.Key, "lines", (*request.RepairRequest).SaleHeader)).
		Configure(func(s *domain.BaseDocumentService[*request.RepairRequest]) {
			prepare := func(ctx context.Context, r, old *request.RepairRequest) error {
				on, err := hold(ctx)
				if err != nil {
					return err
				}
				if !on {
					return apperror.NewValidation("Включите автосервис")
				}
				order, err := growing(ctx, r)
				if err != nil {
					return err
				}
				org := settlement_parties_repo.Reader{}
				if r.OrganizationID == nil {
					r.OrganizationID, err = settlement_parties.DefaultOrganization(ctx, org)
				} else {
					err = settlement_parties.Check(ctx, org, settlement_parties.Parties{OrganizationID: r.OrganizationID})
				}
				if err != nil {
					return err
				}
				if id.IsNil(r.CurrencyID) {
					currency, err := catalog_repo.AccountingCurrency(ctx)
					if err != nil {
						return apperror.NewValidation("Выберите валюту сметы или настройте базовую валюту")
					}
					r.CurrencyID = currency.ID
				}
				if err = checkRequestRefs(ctx, r); err != nil {
					return err
				}
				if err = checkRequestBasis(ctx, r, old, order); err != nil {
					return err
				}
				if err = r.Calculate(ctx, old, sources); err != nil {
					return err
				}
				if old != nil && order.Linked(r) {
					moved, err := vehicle_repo.ReceptionOrigins(ctx, r.ID)
					if err != nil {
						return err
					}
					if err = r.Grow(old, moved); err != nil {
						return err
					}
				}
				r.Decide(old, time.Now())
				return takeRecommendations(ctx, r, old, order)
			}
			s.GetHooks().OnBeforeCreate(func(ctx context.Context, r *request.RepairRequest) error { return prepare(ctx, r, nil) })
			s.GetHooks().OnBeforeUpdate(func(ctx context.Context, r *request.RepairRequest) error {
				old, err := s.GetByIDForUpdate(ctx, r.ID)
				if err != nil {
					return err
				}
				return prepare(ctx, r, old)
			})
			// Serialize deletion with acceptance just as for a change to the estimate.
			s.GetHooks().OnBeforeDelete(func(ctx context.Context, r *request.RepairRequest) error {
				if _, err := s.GetByIDForUpdate(ctx, r.ID); err != nil {
					return err
				}
				if err := unlinked(ctx, r); err != nil {
					return err
				}
				return booked(ctx, r, false)
			})
			s.GetHooks().On(domain.TransactionSetDeletionMark, func(ctx context.Context, r *request.RepairRequest) error {
				if err := unlinked(ctx, r); err != nil {
					return err
				}
				return booked(ctx, r, true)
			})
			s.GetHooks().On(domain.TransactionCreate, vehicle_repo.SaveEstimate)
			s.GetHooks().On(domain.TransactionUpdate, vehicle_repo.SaveEstimate)
			recordStage := func(ctx context.Context, r *request.RepairRequest) error {
				orderID, err := vehicle_repo.OrderForRequest(ctx, r.ID)
				if err != nil {
					return err
				}
				stage := ComputeRepairRequestStage(r, !id.IsNil(orderID))
				return reminder_repo.RecordRepairRequestStage(ctx, r.ID, stage, time.Now().UTC(), parseUserID(appctx.GetUserID(ctx)))
			}
			for _, ev := range []domain.HookEvent{domain.TransactionCreate, domain.TransactionUpdate, domain.TransactionPost, domain.TransactionUnpost} {
				s.GetHooks().On(ev, recordStage)
			}
			syncRecommendations(func(event domain.HookEvent, sync func(context.Context, *request.RepairRequest) error) {
				s.GetHooks().On(event, sync)
			}, request.Definition.Name)
			if reminders != nil {
				syncRecs := func(ctx context.Context, r *request.RepairRequest) error {
					recIDs, err := reminder_repo.ListRecommendationIDsForDocument(ctx, r.ID)
					if err != nil {
						return err
					}
					for _, rid := range recIDs {
						if err := reminders.SyncRecommendation(ctx, rid); err != nil {
							return err
						}
					}
					return nil
				}
				for _, ev := range []domain.HookEvent{
					domain.TransactionCreate, domain.TransactionUpdate,
					domain.TransactionPost, domain.TransactionUnpost,
					domain.TransactionSetDeletionMark, domain.TransactionClearDeletionMark,
					domain.TransactionDelete,
				} {
					s.GetHooks().On(ev, syncRecs)
				}
			}
		})
	reg.RegisterDocument(docs)
	registerRecommendations(reg, docs, reminders)
	accept := registerRepairReception(reg, docs, visit)
	registerEstimateVersions(reg, docs)
	registerRequestBasis(reg, visit)
	const picker = "estimate_pick"
	reg.RegisterProcessing(registry.Processing[request.Pick]{
		Key: picker, Label: "Подбор работ и деталей", Subsystem: "Продажи", Option: AutoService.Key(), Description: "Проверьте состав и тарифы перед добавлением в смету.",
		Commands: []processing.Command[request.Pick]{{Key: "composition", Label: "Показать состав", Preview: func(ctx context.Context, p request.Pick) (processing.Result, error) {
			reads, ok := readaccess.FromContext(ctx)
			if !ok || reads.RequireFields(ctx, "repair_request",
				"id", "version", "deletion_mark", "date", "organization_id", "currency_id", "price_type_id", "vat_mode",
				"vehicle_model_id", "trim_id", "repair_kind_id", "workshop_id", "reasons.reason_id", "reasons.reason_code",
				"lines.reason_code", "lines.item_id", "lines.item_kind", "lines.package_id", "lines.quantity", "lines.unit",
				"lines.time_norm", "lines.tariff", "lines.price", "lines.tariff_choice", "lines.norm_source", "lines.coefficient") != nil {
				return processing.Result{}, apperror.NewForbidden("Нет доступа к условиям сметы")
			}
			r, err := docs.ReadForProcessing(ctx, picker, p.RequestID, false)
			if err != nil {
				return processing.Result{}, err
			}
			if _, err = growing(ctx, r); err != nil {
				return processing.Result{}, err
			}
			preview := sources
			preview.Items = item_repo.Reader{ReadOnly: true}
			preview.Prices = price_type_repo.Reader{ReadOnly: true}
			preview.Taxes = vat_repo.Reader{ReadOnly: true}
			rows, err := r.Preview(ctx, preview, p)
			if err != nil {
				return processing.Result{}, err
			}
			return processing.Output("Состав для сметы", struct {
				Rows []request.Suggestion `json:"rows"`
			}{rows})
		}}},
	})
	return docs, accept
}

func checkRequestRefs(ctx context.Context, r *request.RepairRequest) error {
	refs := references{}
	refs.add("vehicle", r.VehicleID)
	refs.add("vehicle_model", r.ModelID)
	refs.add("vehicle_trim", r.TrimID)
	refs.add("repair_kind", r.RepairKindID)
	refs.add("department", r.DepartmentID)
	refs.add("workshop", r.WorkshopID)
	refs.add("employee", r.AdvisorID)
	refs.add("warehouse", r.WarehouseID)
	refs.add("currency", &r.CurrencyID)
	refs.add("price_type", r.PriceTypeID)
	for _, v := range r.Reasons {
		refs.add("repair_reason", v.ReasonID)
	}
	for _, l := range r.Lines {
		refs.add("work_package", l.PackageID)
		refs.add("item", &l.ItemID)
		refs.add("vat_rate", l.VATRateID)
		refs.add("refusal_reason", l.RefusalReasonID)
	}
	if err := refs.check(ctx, "Проверьте доступность выбранных позиций и справочников заявки"); err != nil {
		return err
	}
	return vehicle_repo.CheckEstimateOwners(ctx, r)
}
