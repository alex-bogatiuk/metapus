# Ревью Lead, цикл 1 (до чтения Astra)

Прочитано: `domain/payments/*`, четыре модели документов, `catalogs/{cash_desk,bank_account}`, `payments_repo`, `content/{money,settlement_parties,seed}.go`, миграция `00006`, `internal/configuration/http_contracts.go`, `auto-form.tsx` (дифф целиком), `money-currency-scale.spec.ts`, матрица Sol. Gates r1 зелёные, включая 7 браузерных сценариев на сборке trade и 30 соседних.

Проверено отдельно:
- Нормализация реквизитов счёта идёт до хуков (`service.go:275–279`): хук неизменности сравнивает уже нормализованные значения.
- Период движений: `Register.add` берёт период документа, если в движении он нулевой; явный `Period: h.Date` в `Header.RegisterMovements` совпадает с ним.
- Правка генератора контрактов: `frontend/configuration/crypto` не изменилась, `http-contracts -check` и `check-configurations` зелёные — выход базы без надстройки прежний, кроме новых сущностей.
- Покрытие: непокрытые строки — возвраты ошибок `Document.Validate`/`Catalog.Validate`, ветка неверного БИК, ошибка SQL в `ActiveAccount`, ветка «касса не найдена» при `Get` в хуке неизменности.

| # | Важность | Файл | Замечание |
|---|---|---|---|
| L1 | minor | `frontend/components/shared/auto-form.tsx` | `handleSave` и `postCurrentDocument` молча выходят при `moneyBlocked`. Пока валюта не загрузилась (`previousScale !== null`) или если её масштаб не читается (`useCurrencyScale` вернул null), нажатие «Записать» ничего не делает и ничего не говорит. Для пустых и непредставимых сумм ошибка у поля есть. |
| L2 | nit | `catalogs/bank_account/model.go:51` | Ветка неверного БИК не покрыта тестом (критерий 10 проверяет номер). |
| L3 | nit | `content/money.go` | Сервис кассы собран вручную (`Service(cashDeskService)`), хотя ей нужен только хук: хватило бы `Configure`, как у видов цен. Счёту свой сервис нужен из-за репозитория. |
| L4 | nit | `domain/payments/movements.go` | `MovementBase{Period: h.Date}` избыточен: платформа ставит период документа сама. |

Блокеров и major у Lead нет.
