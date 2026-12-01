# P001, этап 2: независимое предложение

Постановка: `.agents/consensus/plans/P001-approval-signing-boundary/problem.md` (параметры риска подтверждены пользователем). Регламент: `.agents/consensus/cyber-plan.md`. База знаний: `.agents/consensus/cyber-baseline.md`.

Предложи своё решение независимо: Lead пишет своё параллельно и твоего не видит. Опиши текущее состояние сам, по коду. Постановка даёт ссылки, но проверь их и найди, что она упустила:
- `vault-sign-plugins/tron/internal/` (особенно `tron/approval.go`, `backend/path_sign.go`, `backend/path_merchant_custody.go`) и `vault-sign-plugins/evm/internal/`;
- `internal/configuration/crypto/domain/crypto/money_movement_*.go`, `application/cryptoapp/*approval*`, `infrastructure/crypto/approval_signer/`;
- `deployments/vault-test/worker-policy.hcl.template`, `single-tenant-deployment/docker-compose.yml`;
- документы из раздела «Контур Metapus» базы знаний.

Учитывай ограничения пользователя: из новых компонентов допустим только отдельный сервер политики в отдельном облачном аккаунте. Аппаратных ключей у людей, HSM и KMS, мультиподписи в сети нет. Людей 1–2, только в рабочие часы. Если считаешь, что без одного из запрещённых средств бюджет L не достижим, скажи прямо и посчитай, сколько стоит выход за ограничение и что он даёт.

Нужны:
- архитектура: домены доверия, кто подписывает каждый артефакт, где белые списки, лимиты, остановка;
- как человек подтверждает согласование;
- как меняется политика;
- метрики L, L_fee, D, R, H, P, C;
- пути атаки, которые твоё решение оставляет;
- отвергнутые альтернативы.

Ответ — по схеме `cyber-proposal.json`.
