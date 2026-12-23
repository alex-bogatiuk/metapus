import { expect, test } from "@playwright/test"
import { configToCron, configToPeriod, cronToConfig, describeSchedule, getNextRunDates, getPeriodError, getScheduleDescription, isInvalidDayWindow, scheduleToConfig } from "@/lib/cron-config"
import { wallClock } from "@/lib/timezones"

test("the next run is counted by the clock of the tenant's timezone", () => {
  const daily = cronToConfig("0 0 9 * * *")
  const moment = new Date("2026-12-23T07:00:00Z") // 10:00 in Moscow, 02:00 in New York
  const next = (timezone?: string) => getNextRunDates(daily, 1, wallClock(timezone, moment))[0]
  expect(next("Europe/Moscow")).toEqual(new Date(2026, 11, 24, 9))
  expect(next("America/New_York")).toEqual(new Date(2026, 11, 23, 9))
  expect(wallClock("no such zone", moment)).toBe(moment)
})

test("the dates and the day step of a schedule survive saving", () => {
  const period = { startDate: "2026-12-20", endDate: "2026-12-27", everyDays: 3 }
  const config = scheduleToConfig("30 0 9 * * *", period)
  expect(configToPeriod(config)).toEqual(period)
  expect(configToCron(config)).toBe("30 0 9 * * *")
  expect(getScheduleDescription(config)).toBe("каждые 3 дн.; в 09:00:30; начиная с 20.12.2026; до 27.12.2026 включительно")
  expect(getNextRunDates(config, 5, new Date(2026, 11, 20, 12))).toEqual([new Date(2026, 11, 23, 9, 0, 30), new Date(2026, 11, 26, 9, 0, 30)])
  expect(configToPeriod(scheduleToConfig("0 0 9 * * *", null))).toBeNull()
})

test("the day step counts calendar days across a clock change", () => {
  const config = scheduleToConfig("0 0 9 * * *", { startDate: "2026-03-27", everyDays: 2 })
  expect(getNextRunDates(config, 4, new Date(2026, 2, 27)).map(date => date.getDate())).toEqual([27, 29, 31, 2])
})

test("months are kept without days of the month", () => {
  const config = cronToConfig("0 0 9 * 1,7 *")
  expect(configToCron(config)).toBe("0 0 9 * 1,7 *")
  expect(getNextRunDates(config, 1, new Date(2026, 1, 1))).toEqual([new Date(2026, 6, 1, 9)])
  expect(getScheduleDescription(config)).toBe("каждый день; (январь, июль); в 09:00:00")
})

test("limits that cannot be saved are named", () => {
  const config = cronToConfig("0 0 9 * * *")
  expect(getPeriodError(config)).toBeNull()
  expect(getPeriodError({ ...config, repeatEveryDays: 2 })).toContain("Укажите дату начала")
  expect(getPeriodError({ ...config, startDate: new Date(2026, 11, 2), endDate: new Date(2026, 11, 1) })).toContain("раньше даты начала")
  expect(getPeriodError({ ...config, startDate: new Date(2026, 11, 2, 15), endDate: new Date(2026, 11, 2) })).toBeNull()
})

test("a repeat within the day keeps its exact window and interval", () => {
  const period = { everyDays: 1, dayRepeat: { everyMinutes: 90, until: "13:00:00" } }
  const config = scheduleToConfig("15 30 9 * * *", period)
  expect(configToCron(config)).toBe("15 30 9 * * *")
  expect(configToPeriod(config)).toEqual(period)
  expect(describeSchedule("15 30 9 * * *", period)).toBe("каждый день; с 09:30:15 по 13:00:00; каждые 90 мин.")
  expect(getNextRunDates(config, 4, new Date(2026, 11, 23, 10))).toEqual([
    new Date(2026, 11, 23, 11, 0, 15), new Date(2026, 11, 23, 12, 30, 15), new Date(2026, 11, 24, 9, 30, 15), new Date(2026, 11, 24, 11, 0, 15),
  ])
  const halfHour = scheduleToConfig("0 0 17 * * *", { everyDays: 1, dayRepeat: { everyMinutes: 30, until: "18:00:00" } })
  expect(getNextRunDates(halfHour, 4, new Date(2026, 11, 23, 17, 15)).map(date => [date.getDate(), date.getHours(), date.getMinutes()]))
    .toEqual([[23, 17, 30], [23, 18, 0], [24, 17, 0], [24, 17, 30]])
  expect(isInvalidDayWindow(config)).toBe(false)
  expect(isInvalidDayWindow({ ...config, intervalEndTime: config.intervalStartTime })).toBe(true)
})

test("a cron the dialog cannot show is shown as it is", () => {
  expect(describeSchedule("0 */30 9-18 * * *", null)).toBe("cron: 0 */30 9-18 * * *")
})
