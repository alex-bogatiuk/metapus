package content

import (
	"context"
	"strconv"
	"strings"
	"time"

	service "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

type sheetRequest struct {
	Number string `json:"number" meta:"label:Номер заказ-наряда" binding:"required"`
}

func registerServiceDesk(reg *registry.Registry, visit func(*work_order.WorkOrder) service.Reception) {
	output := registry.DocumentOutputs[work_order.WorkOrder](reg, AutoService)
	forms := printforms.Service{Visit: visit}
	for _, form := range []printing.PrintFormDef{printforms.Full, printforms.Compact, printforms.Act} {
		output.Print(forms.Customer(form), form)
	}
	output.Print(forms.Workshop, printforms.Sheet)
	store := vehicle_repo.Reader{}
	hold := registry.HoldOption(reg, AutoService)
	handover := func(ctx context.Context, p service.Handover, issue bool) (processing.Result, error) {
		reads, ok := readaccess.FromContext(ctx)
		if !ok || reads.RequireFields(ctx, "work_order", "id", "version", "vehicle_id", "repair_kind_id", "deletion_mark") != nil {
			return processing.Result{}, apperror.NewForbidden("Нет доступа к приёмке")
		}
		var actor *id.ID
		if issue {
			if err := security.GetDataScope(ctx).CanMutate(); err != nil {
				return processing.Result{}, err
			}
			on, err := hold(ctx)
			if err != nil {
				return processing.Result{}, err
			}
			if !on {
				return processing.Result{}, apperror.NewValidation("Включите автосервис")
			}
			user, err := id.Parse(appctx.GetUserID(ctx))
			if err != nil || id.IsNil(user) {
				return processing.Result{}, apperror.NewForbidden("Не удалось определить сотрудника")
			}
			actor = &user
		}
		doc, err := output.ReadForProcessing(ctx, "vehicle_handover", p.OrderID, issue)
		if err != nil {
			return processing.Result{}, err
		}
		debt, err := trade.WorkOrderDebt(ctx, doc)
		if err != nil {
			return processing.Result{}, err
		}
		result, err := p.Deliver(ctx, store, doc, visit(doc), debt, actor)
		if err != nil {
			return processing.Result{}, err
		}
		message := "Можно выдать автомобиль"
		if result.HandedOverAt != nil {
			message = "Автомобиль выдан"
		} else if debt != 0 {
			message = "Ожидается оплата"
		}
		return processing.Output(message, struct {
			Debt         string     `json:"debt"`
			HandedOverAt *time.Time `json:"handedOverAt,omitempty"`
		}{strconv.FormatInt(result.Debt.MinorUnitsValue(), 10), result.HandedOverAt})
	}
	reg.RegisterProcessing(registry.Processing[service.Handover]{
		Key: "vehicle_handover", Label: "Выдача автомобиля", Subsystem: "Продажи", Option: AutoService.Key(), Description: "Проверьте расчёты и подтвердите выдачу из закрытого заказ-наряда.",
		Commands: []processing.Command[service.Handover]{
			{Key: "status", Label: "Проверить расчёты", Preview: func(ctx context.Context, p service.Handover) (processing.Result, error) {
				return handover(ctx, p, false)
			}},
			{Key: "deliver", Label: "Выдать автомобиль", Restricted: true, Run: func(ctx context.Context, p service.Handover) (processing.Result, error) {
				return handover(ctx, p, true)
			}},
		},
	})
	reg.RegisterProcessing(registry.Processing[sheetRequest]{
		Key: "work_sheet", Label: "Рабочий лист механика", Subsystem: "Продажи", Option: AutoService.Key(), Description: "Введите номер проведённого наряда, чтобы получить задание и перечень материалов.",
		Commands: []processing.Command[sheetRequest]{{Key: "sheet", Label: "Открыть рабочий лист", Preview: func(ctx context.Context, p sheetRequest) (processing.Result, error) {
			number := strings.TrimSpace(p.Number)
			key, err := store.ByNumber(ctx, number)
			if err != nil {
				return processing.Result{}, err
			}
			doc, err := output.ReadForProcessing(ctx, "work_sheet", key, false)
			if err != nil {
				// Do not reveal whether the number exists outside the reader's scope.
				appErr, known := apperror.AsAppError(err)
				if apperror.IsForbidden(err) || apperror.IsNotFound(err) || known && appErr.Code == apperror.CodeOptionDisabled {
					return processing.Result{}, apperror.NewNotFound("Заказ-наряд", number)
				}
				return processing.Result{}, err
			}
			if doc.Number != number {
				return processing.Result{}, apperror.NewNotFound("Заказ-наряд", number)
			}
			data, err := forms.Workshop(ctx, doc, security.GetFieldPolicy(ctx, "work_order", "read"))
			if err != nil {
				return processing.Result{}, err
			}
			renderer, err := render.NewRenderer()
			if err != nil {
				return processing.Result{}, err
			}
			var page strings.Builder
			if err := renderer.Render(&page, printing.TableTemplate, data); err != nil {
				return processing.Result{}, err
			}
			return processing.Result{Message: "Рабочий лист № " + number, Page: page.String()}, nil
		}}},
	})
}
