import type {
    CounterpartyListRow,
    CounterpartyResponse,
    CreateCounterpartyRequest,
    UpdateCounterpartyRequest,
    OrganizationListRow,
    OrganizationResponse,
    CreateOrganizationRequest,
    UpdateOrganizationRequest,
} from "@/types/catalog"
import { createCatalogApi } from "./core"

export const catalogsApi = {
    counterparties: createCatalogApi<CounterpartyResponse, CreateCounterpartyRequest, UpdateCounterpartyRequest, CounterpartyListRow>("/catalog/counterparties"),

    organizations: createCatalogApi<OrganizationResponse, CreateOrganizationRequest, UpdateOrganizationRequest, OrganizationListRow>("/catalog/organizations"),
}
