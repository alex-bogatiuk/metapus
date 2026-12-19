# Общие настройки скриптов консенсуса (подключается через source).

# Пути, которые не относятся к работе исполнителя: папка консенсуса и файлы,
# которые переписывают инструменты разработки (next dev меняет next-env.d.ts).
# Их не видят gates, snapshot и diffcover.py.
consensus_excludes=(
  ':(exclude).agents/consensus'
  ':(exclude)frontend/next-env.d.ts'
)

# Одноразовый Postgres интеграционных тестов.
consensus_pg_port=55432
consensus_pg_dsn="postgres://postgres:postgres@localhost:$consensus_pg_port/postgres?sslmode=disable"

# Код выхода «не дефект работы, а лимит или окружение»: исполнитель упёрся в лимит
# подписки, у gates нет Postgres. Lead исправляет причину и повторяет шаг.
consensus_tempfail=75

# Строка в <task-dir>/cost.jsonl: токены и время вызова агента.
#   consensus_cost <task-dir> <json>
consensus_cost() {
  printf '%s\n' "$2" >>"$1/cost.jsonl"
}
