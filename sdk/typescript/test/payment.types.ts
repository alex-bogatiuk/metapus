import type { Invoice } from "../dist/index.js";

declare const invoice: Invoice;

const payment = invoice.payments[0];
const eventKind: "native_value" | "contract_log" | "internal_value" = payment.eventKind;
const eventIndex: number = payment.eventIndex;
const feeAmount: string = payment.feeAmount;
const netAmount: string = payment.netAmount;
payment.eventKind = "native_value";
payment.eventKind = "contract_log";
payment.eventKind = "internal_value";
// @ts-expect-error Unknown event kinds are outside the Merchant API contract.
payment.eventKind = "unknown";
// @ts-expect-error The Merchant API removed logIndex.
payment.logIndex;
