import { expect, test } from "@playwright/test"
import { formatAuditChanges } from "../../lib/audit-format"
import type { JsonObject } from "../../lib/json-value"

const texts = (action: string, changes?: JsonObject) => formatAuditChanges(action, changes).map((line) => line.text)

test("a moved user is named by email in both profiles", () => {
  expect(texts("assign_user", { userId: "u", userEmail: "clerk@example.test", previousProfile: "Склад" }))
    .toEqual(["Назначен пользователь «clerk@example.test» вместо профиля «Склад»"])
  expect(texts("assign_user", { userId: "u", userEmail: "clerk@example.test" })).toEqual(["Назначен пользователь «clerk@example.test»"])
  expect(texts("remove_user", { userId: "u", userEmail: "clerk@example.test", newProfile: "Офис" }))
    .toEqual(["Снят пользователь «clerk@example.test»: назначен профиль «Офис»"])
})

test("an update lists every changed field", () => {
  expect(texts("update", {
    name: { old: "Склад", new: "Склад 2" },
    description: { old: null, new: "Для кладовщиков" },
    dimensions: { old: { organization: ["a"] }, new: { organization: ["a", "b"] } },
    entityDimensions: { old: { "*": { organization: ["a"] } }, new: null },
    fieldPolicies: { old: null, new: { "*:read": { allowedFields: ["*"] }, "*:write": { allowedFields: ["*"] } } },
  })).toEqual([
    "Название: «Склад» → «Склад 2»",
    "Описание: установлено «Для кладовщиков»",
    "Доступ к данным: «организации: 1» → «организации: 2»",
    "Доступ к данным по объектам: убрано (было «Все сущности (организации: 1)»)",
    "Скрытие полей: установлено «2 ограничения (Все сущности)»",
  ])
})

test("a swapped item is not shown as the same value", () => {
  expect(texts("update", { dimensions: { old: { organization: ["a"] }, new: { organization: ["b"] } } }))
    .toEqual(["Доступ к данным: изменён состав («организации: 1»)"])
})

test("rule records name the rule and its new name", () => {
  expect(texts("update_rule", { ruleId: "r", ruleName: "Запрет", name: { old: "Запрет", new: "Запрет удаления" }, enabled: { old: true, new: false } }))
    .toEqual(["Изменено условие «Запрет»", "Название: «Запрет» → «Запрет удаления»", "Активность: «Включено» → «Отключено»"])
  expect(texts("delete_rule", { ruleId: "r", ruleName: "Запрет", name: "Запрет", effect: "deny", actions: ["read", "delete"] }))
    .toEqual(["Удалено условие «Запрет»", "Эффект: Запретить", "Действия: read, delete"])
})

test("a deleted profile tells who lost it", () => {
  expect(texts("delete", { code: "STORE", name: "Склад", userEmails: ["a@example.test", "b@example.test"] }))
    .toEqual(["Удалён профиль «Склад»", "Код: STORE", "Профиль снят с пользователей: a@example.test, b@example.test"])
  expect(texts("create")).toEqual([])
})
