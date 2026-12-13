## Сделано

Исправлены оба замечания четвёртого цикла. Изменены три файла фронтенда.

| Замечание | Изменение | Тест |
|---|---|---|
| N1 | `auto-form.tsx` — состояние первой записи документа хранится на уровне вкладки и восстанавливается после повторного монтирования. При переходе на `editPath` вместе с черновиком переносится актуальный `pendingMoneyScale`. | `first save keeps currency locked after switching tabs during POST` |
| N2 | `table-part-editor.tsx` — сканер и асинхронная вставка используют общую ревизию редактора. Ответ поиска игнорируется после размонтирования, изменения строк, валюты или масштаба. | `a delayed scan cannot restore RUB amounts after reopening the tab in JPY` |

В `frontend/tests/money-currency-scale.spec.ts` добавлены два сценария. Всего 22 сценария.

N3 оставлено без изменений.

## Критерии приёмки

Критерии 1–15 подтверждены предыдущими gates. В этом цикле изменены только проверки критерия 16.

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 16 · N1 | `frontend/tests/money-currency-scale.spec.ts` · `first save keeps currency locked after switching tabs during POST` | POST с `amount: "10000"` задержан. После перехода на главную вкладку и обратно валюта заблокирована. После завершения POST и смены RUB → JPY следующий PUT содержит `amount: "100"`. |
| 16 · N2 | `frontend/tests/money-currency-scale.spec.ts` · `a delayed scan cannot restore RUB amounts after reopening the tab in JPY` | Поиск отсканированного товара задержан. После переключения вкладок и пересчёта RUB → JPY сервер возвращает соответствующий товар. В PUT остаётся одна строка с `price: "125"`, `amount: "125"` и `quantity: 1`. |

## Проверки

Все команды выполнены из `frontend/`.

| Команда | Результат |
|---|---|
| `npx tsc --noEmit` | PASS, код 0, вывод пустой |
| `npm run lint` | PASS, код 0, без предупреждений |
| `npm run test:unit` | PASS — `255 passed (1.5s)` |
| `E2E_CONFIGURATION=trade npx playwright test tests/money-currency-scale.spec.ts` | BLOCKED — Chromium не запустился |
| `git diff --check` для изменённых компонентов | PASS |

Последние строки ESLint:

```text
> metapus-ui@0.1.0 lint
> eslint .
```

Последние строки штатных тестов:

```text
✓ 255 tests/unit/widget-registry.spec.ts:11:5 › widget registry validates configs before rendering and before publishing changes (4ms)

255 passed (1.5s)
```

Ошибка браузерного прогона:

```text
Error: browserType.launch: Target page, context or browser has been closed
FATAL:base/apple/mach_port_rendezvous_mac.cc:159
bootstrap_check_in org.chromium.Chromium.MachPortRendezvousServer.7949:
Permission denied (1100)

22 failed
```

Все 22 сценария остановились до выполнения браузерных проверок.

Дополнительно изолированно проверил изменённую логику в Node с имитацией React-хуков.

```text
N1: remount lock and unlock, live pending scale 0, 2 and null transferred
N2 unchanged applied 1
N2 unmount applied 0
N2 rows applied 0
N2 currencyId applied 0
N2 scale applied 0
```

## Отступления

- Браузерный прогон требует внешних gates. macOS блокирует запуск Chromium в песочнице. Автоматическое согласование повторного запуска вне песочницы отклонено с `Rejected("approval request failed")`.
- Изолированные проверки подтверждают логику обработки состояния. Фактическое поведение интерфейса и HTTP-запросов остаётся проверить в браузере.

Go-код, `.agents/` и `cmd/scaffold/register_import_measure_integration_test.go` не трогал. Ветку не переключал, коммитов не создавал.

## Вопросы к архитекторам

Нет.