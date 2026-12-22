import { expect, test } from "@playwright/test"
import { useTabsStore } from "@/stores/useTabsStore"

const store = useTabsStore.getState
const isDirty = () => store().tabs.find((tab) => tab.id === "/settings")?.isDirty

test.beforeEach(() => { useTabsStore.setState({ tabs: [{ id: "/settings", title: "Настройки", url: "/settings" }] }) })

test("a tab stays unsaved until each of its drafts is clean", () => {
  store().setTabDirty("/settings", true)
  store().setTabDirty("/settings", true, "walletPools")
  store().setTabDirty("/settings", true, "walletPools")
  store().setTabDirty("/settings", false)
  expect(isDirty()).toBe(true)
  store().setTabDirty("/settings", false, "walletPools")
  expect(isDirty()).toBe(false)
})

test("a tab opened as unsaved is cleaned by its own form only", () => {
  useTabsStore.setState({ tabs: [{ id: "/settings", title: "Настройки", url: "/settings", isDirty: true }] })
  store().setTabDirty("/settings", false, "walletPools")
  expect(isDirty()).toBe(true)
  store().setTabDirty("/settings", false)
  expect(isDirty()).toBe(false)
})
