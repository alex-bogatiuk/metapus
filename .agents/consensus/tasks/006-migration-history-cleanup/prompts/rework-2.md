Ревью цикла 2 задачи `.agents/consensus/tasks/006-migration-history-cleanup/spec.md` приняло четыре замечания (сводка — `.agents/consensus/tasks/006-migration-history-cleanup/review-r2.md`). Исправь их в рабочем дереве и закончи отчётом в формате `sol-r2.md`. Стадия MVP: без слоёв совместимости; `.agents/` не трогай.

1. **A2-N1 (major).** `goose.NewProvider` по умолчанию подмешивает Go-миграции из глобального реестра процесса (`goose/v3@v3.27.0/provider.go:105`). Нетранзакционную Go-миграцию goose выполняет через `*sql.DB` (`provider_run.go`, `runIndividually`, ветка `TypeGo`). При `MaxOpenConns(1)` и удержанном соединении `Run` зависнет под блокировкой тенанта. Своих Go-миграций у Metapus нет. Передай `goose.WithDisableGlobalRegistry(true)` всем провайдерам: `tenantSource.provider` и, для единообразия, `RunMeta`.
   - Тест: в отдельном процессе (повторный запуск тестового бинарника с флагом окружения, чтобы глобальная регистрация не попала в другие тесты пакета) зарегистрируй постороннюю NoTx Go-миграцию со свободным номером.
   - Через `ListSources` убедись, что провайдер слоя видит только миграции переданного источника.

2. **A2-N2.** Ветка «tenant migration session was lost» в `openTenantDB` не покрыта: тест гонки останется зелёным и без запрета переподключения. Добавь интеграционный тест с именем по шаблону `^Test(RunAll|FreshSchema|RunRefuses|RunMarks|PlatformPermission)`, например `TestRunRefusesToContinueAfterLosingItsSession`.
   - На одноразовой базе возьми ключ через `openTenantDB` и `lockTenantMigrations`.
   - Завершай этот backend из контрольного соединения (`pg_terminate_backend`).
   - Старый пул должен отвергать последующие запросы.
   - Новый `Run` должен получить ключ и завершиться успешно.

3. **A2-N3.** В `crypto_contract_test.go` исключение для межмодульного ограничения проверяет только начало строки: `ALTER TABLE x ADD CONSTRAINT chk_x CHECK (y > 0), ADD COLUMN z int;` проходит. Разрешай в исключении ровно одно действие `ADD CONSTRAINT`. Добавь в `TestTransitionalDDLChecksAlterTableAcrossHistories`:
   - отрицательный пример с `, ADD COLUMN` после `CHECK`;
   - положительный пример с запятой внутри составного `FOREIGN KEY (a, b) REFERENCES z(a, b)`.
   Действующие миграции должны проходить.

4. **A2-N4.** В `db/migrations/README.md` (раздел о блокировке, около строки 84) напиши, что DSN мигратора должен держать один backend PostgreSQL на весь `Run`: прямое подключение либо PgBouncer в режиме session pooling, но не transaction pooling. То же условие кратко добавь в комментарий `openTenantDB`.

Прогони команды из файла `integration` задачи и unit-тесты пакета `migration`.
