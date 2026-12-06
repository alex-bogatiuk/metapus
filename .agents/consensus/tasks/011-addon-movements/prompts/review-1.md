# Задача 011, ревью, цикл 1

Spec — `.agents/consensus/tasks/011-addon-movements/spec.md` (согласован после твоего раунда проектирования, `design-discussion.md`). Отчёт Sol — `sol-r1.md` (материал для проверки, не истина).

Материал: `diff-r1.patch` (всё от HEAD, включая новые файлы), `gates-r1.log`, `integration-r1.log`, `coverage-r1.txt`. Свои замечания Lead пишет отдельно и покажет после сведения.

## Что проверить
1. Закрыты ли твои N1–N9 проектирования и доказывают ли это тесты.
2. Проверка владельца: `accumulation.Collect` с `addOn`/`owners`, `Visitor.CollectMovements`, `InstallRegisters`. Можно ли надстройке записать в регистр базы, платформы, расширений или в незарегистрированный ключ? Не ломается ли сбор у документов без источников и у движков без реестра?
3. Движок: `planningVisitor`, `doPost`, `beginControls`/`planControl` с общим набором. Порядок сбора и блокировок, перепроведение, отмена проведения, движки с `PostingModules` (крипто, торговля).
4. Слои: `RegisterInLayer` во всех путях сборки (`Compose`, `stacked.Register`, `stacked.Server`, `OwnHTTPContractBundles`, `PlatformHTTPContractBundles`), утечка в `pkg/sdk`, симметричные коллизии ключей и таблиц.
5. FLS «Движений документа»: `AddOnMovementSources` в `readaccess`, `registerDocumentMetadata`, `BuildReadRegistry`, `authorized_read.go`. Есть ли путь, где колонка регистра надстройки видна при закрытом поле документа?
6. Восстановление данных надстройки: `Extension.beforeWrite`, `ExtendedParts.RestoreMissingParts`, геттеры `Read`/`ReadLine`.
7. «Автобизнес»: регистр `car_recommendations`, миграция `00005`, доменная функция и обёртка, статусы.
8. Обёртки `pkg/sdk`: только делегирование; версия 4.2.0. Документация.
9. Нет ли регрессий вне названных мест.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, …
