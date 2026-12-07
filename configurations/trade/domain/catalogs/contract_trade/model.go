// Package contract_trade is the trade base's extension of the platform's
// contracts (cat_contracts__trade): the sales price type that a new customer
// order under the contract takes before the main price type.
package contract_trade

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/catalogs/contract"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// CodePriceTypeForSupply: a supplier contract has no sales price type.
const CodePriceTypeForSupply = "TRADE_CONTRACT_PRICE_TYPE_FOR_SUPPLY"

// ContractTrade is the base's fields of a contract.
type ContractTrade struct {
	PriceTypeID *id.ID `db:"price_type_id" json:"priceTypeId,omitempty" meta:"label:Вид цен продажи,ref:price_type"`
}

// Validate rejects a zero price type ID; an empty field is allowed.
func (e *ContractTrade) Validate(_ context.Context) error {
	if e.PriceTypeID != nil && id.IsNil(*e.PriceTypeID) {
		return apperror.NewValidation("Выберите вид цен продажи или оставьте поле пустым").WithDetail("field", "price_type_id")
	}
	return nil
}

// Reader reads the saved sales price type of a contract, if any.
type Reader interface {
	ContractPriceType(ctx context.Context, contractID id.ID) (*id.ID, error)
}

// BeforeWrite is the extension's write hook: only a sales or other contract
// takes a price type, which must exist, be unmarked unless the contract
// already had it, and be in the contract's currency if the contract has one.
// Take the shared catalog lock before Get holds the row, so a batch of
// contracts can read multiple price types while their writers wait.
func BeforeWrite(priceTypes price_type.Reader, contracts Reader) func(context.Context, *contract.Contract, *ContractTrade) error {
	return func(ctx context.Context, item *contract.Contract, ext *ContractTrade) error {
		if ext.PriceTypeID == nil {
			return nil
		}
		if item.Type == contract.TypeSupply {
			return apperror.NewBusinessRule(CodePriceTypeForSupply, "Вид цен продажи нельзя указать в договоре с поставщиком")
		}
		if err := priceTypes.LockReads(ctx); err != nil {
			return err
		}
		info, err := priceTypes.Get(ctx, *ext.PriceTypeID)
		if err != nil {
			return err
		}
		if info.DeletionMark {
			stored, err := contracts.ContractPriceType(ctx, item.ID)
			if err != nil {
				return err
			}
			if stored == nil || *stored != *ext.PriceTypeID {
				return apperror.NewBusinessRule(price_type.CodeInvalid, "Выберите действующий вид цен")
			}
		}
		if item.CurrencyID != nil && *item.CurrencyID != info.CurrencyID {
			return apperror.NewBusinessRule(price_type.CodeCurrencyMismatch, "Валюта вида цен не совпадает с валютой договора")
		}
		return nil
	}
}
