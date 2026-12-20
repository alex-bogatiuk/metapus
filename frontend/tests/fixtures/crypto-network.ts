import type { CryptoNetworkStateResponse } from "@/configuration/crypto/types/generated/http-contracts"
import { ids } from "../helpers"

export function networkState(now: string): CryptoNetworkStateResponse {
  return {
    network: { id: ids.network, code: "ETHEREUM-SEPOLIA", family: "evm", networkIdentifier: "11155111", nativeTokenId: ids.token, nativeTokenSymbol: "ETH", nativeDecimals: 18, requiredConfirmations: 12, finalityMode: "confirmations" },
    watching: true,
    capabilities: { family: "evm", walletProvisioning: "derived", requiredRpcRoles: ["rpc"], externalResourceMode: "none", sequenceModel: "account_nonce", checkpointTimeUnit: "unix_seconds", tokenAccountModel: "same_address", minWatcherLagSeconds: 60, supportsReplacement: true },
    policy: { networkId: ids.network, enabled: false, perTransactionMaxFeeMinor: "3000000000000000", dailyNetworkFeeBudgetMinor: "50000000000000000", feeFunding: { mode: "source_only", dailyBudgetMinor: "0", minFeeWalletBalanceMinor: "0", minSourceWalletResidualMinor: "0", maxFundingAmountMinor: "0" }, retryDelaySeconds: 15, rpcFailureThreshold: 3, rpcOpenSeconds: 30, version: 1, updatedBy: "admin", createdAt: now, updatedAt: now },
    runtime: { networkId: ids.network, rpcEndpoints: [], signerReady: true, resourceProviderReady: false, resourceProviderState: "unconfigured", observedAt: now, operationalHold: false },
  }
}
