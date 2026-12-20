export type TreasuryWithdrawalStatus =
  | "pending_signature"
  | "pending_approval"
  | "approved"
  | "signing"
  | "broadcast"
  | "confirmed"
  | "held"
  | "rejected"
  | "failed"

export type ExternalOutflowClassification =
  | "matched_basis"
  | "unauthorized_loss"
  | "false_positive_or_reorg"
