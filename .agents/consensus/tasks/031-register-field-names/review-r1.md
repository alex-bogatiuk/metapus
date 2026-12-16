# 031 — ревью цикла 1

По указанию пользователя ревью архитектора (Astra) не проводилось: Lead проверил работу Sol сам и доделал замечания без возврата исполнителю.

Gates цикла 1 — зелёные (`gates-r1.log`), включая полный интеграционный прогон пакетов `integration`, сборку всех конфигураций и фронтенд. Без покрытия 6 изменённых строк (`coverage-r1.txt`): пустая/не-структурная модель в `DocFieldTypes`, `DocSample`, `docType`.

| # | Важность | Замечание | Решение |
|---|---|---|---|
| L1 | minor | `/meta/:name/mock`, `GenerateMock`, `api.meta.getMock` остались без потребителей: песочница CEL — единственный — перешла на `GET /security/rules/fields/:entity` | Lead удалил маршрут, обработчик, `GenerateMock`/`mockValue`, контракт `EntityMockResponse`, клиент; контракты перегенерированы (правило MVP: без мёртвого кода) |
| L2 | nit | `dto.PolicyRuleField`/`PolicyRuleFieldsResponse` без doc-комментариев; `PolicyRuleFieldsResponse` в реестре контрактов вне алфавитного порядка | Lead добавил комментарии и переставил |
| L3 | nit | `auth-security.md` (FLS) всё ещё говорил «CEL называет поля так, как показывает `/meta`» | Lead исправил: JSON-имена у всех сущностей |
| L4 | minor | непокрытые строки `DocFieldTypes`/`DocSample`/`docType` | Lead дополнил `TestDocSampleUsesZeroModel`: `nil`, не структура, nil-указатель, ранняя остановка последовательности |

Матрица критериев Sol сверена: тесты 4–7 различают вычисление и отказ, проверяют точные наборы строк и видимость разрешённой строки; 1 — отдельные подтесты на каждую причину отказа `NewSchema`.

После правок Lead: `go test -short ./internal/... ./configurations/... ./cmd/... ./pkg/sdk/...`, `go vet` (+`-tags integration`), `golangci-lint` (0), `http-contracts -check`, `make check-configurations`, фронтенд `tsc`/ESLint/268 unit — зелёные.

Блокеров и major нет — срез готов к коммиту после согласия пользователя.
