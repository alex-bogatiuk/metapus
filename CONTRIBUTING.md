# Contributing to Metapus

Thank you for your interest in contributing to Metapus! 🎉

We welcome contributions of all kinds — bug fixes, new features, documentation
improvements, and ideas. Please take a moment to review this guide before
submitting your contribution.

---

## ⚖️ Contributor License Agreement (CLA)

**Before your contribution can be accepted, you must agree to our
[Contributor License Agreement (CLA)](./CLA.md).**

Metapus is open source under the [GNU Affero General Public License, version 3 or later](./LICENSE).
The CLA lets the Maintainer include your contributions in Metapus, operate
a hosted service and offer separate commercial licenses. **You retain
ownership of your contributions.**

### How to agree

Include the following statement in your **first Pull Request**:

> I have read the Metapus CLA version 1.2 and I agree to its terms.

Or add your name, GitHub handle, date and CLA version to the contributors
table in [CLA.md](./CLA.md).

---

## 🚀 Getting Started

### Prerequisites

- **Go** 1.27+
- **Node.js** 20.9+ and **npm**
- **PostgreSQL** 17 (the bundled Compose image)
- **Docker Compose** and **PowerShell 7** for the local bootstrap scripts

### Local Setup

```bash
# Clone the repository
git clone https://github.com/alex-bogatiuk/metapus.git
cd metapus

# Infrastructure, tenant, migrations, seed and local signing configuration
pwsh ./scripts/dev/crypto-setup.ps1

# Backend (keep running in a separate terminal)
pwsh ./scripts/dev/crypto-run-server.ps1

# Frontend (another terminal)
cd frontend
npm ci
npm run dev
```

---

## 📋 Contribution Workflow

1. **Fork** the repository and create a feature branch:
   ```bash
   git checkout -b feature/my-feature
   ```

2. **Make your changes**, following the coding guidelines below.

3. **Run checks** before committing:
   ```bash
   # Backend
   go vet ./...
   go test ./...

   # Integration tests: a disposable in-memory PostgreSQL on port 55432
   make test-db            # recreates it; every database in it is dropped
   make test-integration   # full gate; pass packages to go run ./cmd/integration-test for a subset

   # Frontend
   cd frontend
   npm run typecheck
   npm run lint
   ```

4. **Commit** with a clear, descriptive message:
   ```
   feat(catalogs): add contractor catalog
   fix(documents): correct VAT calculation rounding
   ```

5. **Open a Pull Request** against the `main` branch.

---

## 🏗️ Coding Guidelines

### Backend (Go)

- Dependencies point inward: `infrastructure` / `application` → `domain` → `core`.
  Composition roots in `cmd/` wire the implementations.
- Use **Generic base types** (`BaseCatalogRepo[T]`, `CatalogService[T]`, `BaseHandler[T]`)
  for standard CRUD — do not copy-paste boilerplate.
- Keep business logic in the **domain layer** — no `http` or `pgx` imports in domain models.
- All new entities must have `Validate(ctx)` method.
- Use `apperror.AppError` for error handling.

### Frontend (TypeScript / React)

- **No `any`** in new code.
- Use `createCatalogApi` for catalog clients and metadata-driven document actions.
- Use **Generic Page Components** (`CatalogListPage`, `ListContent`) for list views.
- Use **Custom Hooks** (`useCatalogForm`, `useDocumentListPage`) for orchestration.
- Money/amounts must respect `decimalPlaces` — never hardcode divisors like `100`.

### General

- Write meaningful commit messages (see format above).
- Add/update tests for new functionality.
- Keep PRs focused — one feature or fix per PR.

---

## 🐛 Bug Reports

Please open an issue with:

- A clear title and description.
- Steps to reproduce.
- Expected vs. actual behavior.
- Environment details (OS, Go version, Node version, browser).

---

## 💡 Feature Requests

Open an issue with the `enhancement` label. Describe:

- The problem you're trying to solve.
- Your proposed solution.
- Any alternatives you've considered.

---

## 📜 License

By contributing to Metapus, you agree to the publication of your contributions
under [AGPL-3.0-or-later](./LICENSE), subject to the [CLA](./CLA.md).
Identify any third-party material and its license in your pull request.
Preserve the applicable notices and license texts.

---

Thank you for helping make Metapus better! 🚀
