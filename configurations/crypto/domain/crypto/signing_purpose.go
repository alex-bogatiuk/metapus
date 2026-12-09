package crypto

type SigningPurpose string

const (
	SigningPurposeWithdrawal SigningPurpose = "withdrawal"
	SigningPurposeSweep      SigningPurpose = "sweep"
	SigningPurposeTreasury   SigningPurpose = "treasury_withdrawal"
	// SigningPurposeReceiptRefund returns an unidentified receipt to its
	// sender from a platform wallet. The signing plugins check it apart from
	// treasury withdrawals: level 3 and a separate daily window (P001 S8).
	SigningPurposeReceiptRefund SigningPurpose = "treasury_receipt_refund"
	SigningPurposeActivation    SigningPurpose = "activation"
	SigningPurposeNativeFunding SigningPurpose = "native_funding"
)

func (p SigningPurpose) Valid() bool {
	switch p {
	case SigningPurposeWithdrawal,
		SigningPurposeSweep,
		SigningPurposeTreasury,
		SigningPurposeReceiptRefund,
		SigningPurposeActivation,
		SigningPurposeNativeFunding:
		return true
	default:
		return false
	}
}

func (p SigningPurpose) RequiresApprovalBundle() bool {
	return p == SigningPurposeWithdrawal || p.IsTreasury()
}

// IsTreasury reports the purposes of a treasury withdrawal document: they
// spend a platform wallet, never merchant principal.
func (p SigningPurpose) IsTreasury() bool {
	return p == SigningPurposeTreasury || p == SigningPurposeReceiptRefund
}
