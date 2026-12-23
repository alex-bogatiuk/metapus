// lib/cron-config.ts
// Schedule configuration: UI-friendly ScheduleConfig ↔ 6-field CRON conversion.
// Adapted from example/ for production use in automation rules.

import { differenceInCalendarDays, format, startOfDay } from "date-fns"
import { calendarDay, parseWireDate } from "@/lib/calendar-date"
import type { SchedulePeriod } from "@/types/automation"

// Дни недели
export const WEEKDAYS = [
  { value: 1, label: "Пн", fullLabel: "Понедельник" },
  { value: 2, label: "Вт", fullLabel: "Вторник" },
  { value: 3, label: "Ср", fullLabel: "Среда" },
  { value: 4, label: "Чт", fullLabel: "Четверг" },
  { value: 5, label: "Пт", fullLabel: "Пятница" },
  { value: 6, label: "Сб", fullLabel: "Суббота" },
  { value: 0, label: "Вс", fullLabel: "Воскресенье" },
] as const

// Месяцы
export const MONTHS = [
  { value: 1, label: "Январь" },
  { value: 2, label: "Февраль" },
  { value: 3, label: "Март" },
  { value: 4, label: "Апрель" },
  { value: 5, label: "Май" },
  { value: 6, label: "Июнь" },
  { value: 7, label: "Июль" },
  { value: 8, label: "Август" },
  { value: 9, label: "Сентябрь" },
  { value: 10, label: "Октябрь" },
  { value: 11, label: "Ноябрь" },
  { value: 12, label: "Декабрь" },
] as const

// Режим дневного расписания
export type DailyMode = "once" | "interval"

// Полная конфигурация расписания в стиле 1С
export interface ScheduleConfig {
  // Общие настройки
  startDate: Date | null
  endDate: Date | null
  repeatEveryDays: number // Повторять каждые N дней (1 = каждый день)
  
  // Дневное расписание
  dailyMode: DailyMode
  dailyTime: { hour: number; minute: number; second: number }
  // Для интервального режима
  intervalStartTime: { hour: number; minute: number; second: number }
  intervalEndTime: { hour: number; minute: number; second: number }
  intervalMinutes: number // Интервал повтора в минутах
  
  // Недельное расписание
  weeklyEnabled: boolean
  weekdays: number[] // 0-6, где 0 = Вс
  
  // Месячное расписание
  monthlyEnabled: boolean
  monthDays: number[] // 1-31
  months: number[] // 1-12
}

// Дефолтная конфигурация
export function getDefaultScheduleConfig(): ScheduleConfig {
  return {
    startDate: null,
    endDate: null,
    repeatEveryDays: 1,
    
    dailyMode: "once",
    dailyTime: { hour: 9, minute: 0, second: 0 },
    intervalStartTime: { hour: 9, minute: 0, second: 0 },
    intervalEndTime: { hour: 18, minute: 0, second: 0 },
    intervalMinutes: 60,
    
    weeklyEnabled: false,
    weekdays: [],
    
    monthlyEnabled: false,
    monthDays: [],
    months: [],
  }
}

type ClockTime = ScheduleConfig["dailyTime"]

function clockText({ hour, minute, second }: ClockTime): string {
  return [hour, minute, second].map(part => part.toString().padStart(2, "0")).join(":")
}

function parseClock(text: string): ClockTime {
  const [hour = 0, minute = 0, second = 0] = text.split(":").map(Number)
  return { hour, minute, second }
}

function clockSeconds({ hour, minute, second }: ClockTime): number {
  return hour * 3600 + minute * 60 + second
}

/** Переводит сохранённое расписание правила в поля окна: время cron — первый запуск дня. */
export function scheduleToConfig(cron: string, period: SchedulePeriod | null): ScheduleConfig {
  const config = cronToConfig(cron)
  if (period?.dayRepeat) {
    config.dailyMode = "interval"
    config.intervalStartTime = config.dailyTime
    config.intervalEndTime = parseClock(period.dayRepeat.until)
    config.intervalMinutes = period.dayRepeat.everyMinutes
  }
  return {
    ...config,
    startDate: (period?.startDate && parseWireDate(period.startDate)) || null,
    endDate: (period?.endDate && parseWireDate(period.endDate)) || null,
    repeatEveryDays: period?.everyDays ?? 1,
  }
}

/** Cron, заданный не окном: его часов и дней в полях окна нет. */
export function isCustomCron(cron: string): boolean {
  return configToCron(cronToConfig(cron)) !== cron
}

/** Описание сохранённого расписания; cron, заданный не окном, показывается как есть. */
export function describeSchedule(cron: string, period: SchedulePeriod | null): string {
  return isCustomCron(cron) ? `cron: ${cron}` : getScheduleDescription(scheduleToConfig(cron, period))
}

/** Даты и повтор, которых нет в cron; null, если хватает одного cron. */
export function configToPeriod(config: ScheduleConfig): SchedulePeriod | null {
  const repeats = config.dailyMode === "interval"
  if (!config.startDate && !config.endDate && config.repeatEveryDays <= 1 && !repeats) return null
  return {
    startDate: config.startDate ? calendarDay(config.startDate) : undefined,
    endDate: config.endDate ? calendarDay(config.endDate) : undefined,
    everyDays: config.repeatEveryDays,
    dayRepeat: repeats ? { everyMinutes: config.intervalMinutes, until: clockText(config.intervalEndTime) } : undefined,
  }
}

/** Окно повтора в течение дня заканчивается не позже, чем начинается. */
export function isInvalidDayWindow(config: ScheduleConfig): boolean {
  return config.dailyMode === "interval" && clockSeconds(config.intervalStartTime) >= clockSeconds(config.intervalEndTime)
}

/** Почему даты и повтор нельзя сохранить; те же правила проверяет сервер. */
export function getPeriodError(config: ScheduleConfig): string | null {
  if (config.repeatEveryDays > 1 && !config.startDate) return "Укажите дату начала: от неё отсчитываются дни повтора"
  if (config.startDate && config.endDate && calendarDay(config.endDate) < calendarDay(config.startDate)) return "Дата окончания раньше даты начала"
  return null
}

// Генерация человекочитаемого описания расписания
export function getScheduleDescription(config: ScheduleConfig): string {
  const parts: string[] = []

  if (config.weeklyEnabled && config.weekdays.length > 0) {
    const dayNames = config.weekdays
      .map(d => WEEKDAYS.find(w => w.value === d)?.label)
      .filter(Boolean)
      .join(", ")
    parts.push(`по ${dayNames}`)
  }
  if (config.monthlyEnabled && config.monthDays.length > 0) {
    parts.push(`${config.monthDays.join(", ")}-го числа`)
  }
  if (config.repeatEveryDays > 1) {
    parts.push(`каждые ${config.repeatEveryDays} дн.`)
  } else if (parts.length === 0) {
    parts.push("каждый день")
  }
  if (config.monthlyEnabled && config.months.length > 0 && config.months.length < 12) {
    const monthNames = config.months
      .map(m => MONTHS.find(mo => mo.value === m)?.label.toLowerCase())
      .filter(Boolean)
      .join(", ")
    parts.push(`(${monthNames})`)
  } else if (config.monthlyEnabled && config.monthDays.length > 0) {
    parts.push("каждого месяца")
  }

  // Время запуска
  if (config.dailyMode === "once") {
    parts.push(`в ${clockText(config.dailyTime)}`)
  } else {
    parts.push(`с ${clockText(config.intervalStartTime)} по ${clockText(config.intervalEndTime)}`)
    parts.push(config.intervalMinutes % 60 === 0 ? `каждые ${config.intervalMinutes / 60} ч.` : `каждые ${config.intervalMinutes} мин.`)
  }

  if (config.startDate) parts.push(`начиная с ${format(config.startDate, "dd.MM.yyyy")}`)
  if (config.endDate) parts.push(`до ${format(config.endDate, "dd.MM.yyyy")} включительно`)

  return parts.join("; ")
}

// Конвертация конфигурации в CRON выражение (6-field: sec min hr dom mon dow)
export function configToCron(config: ScheduleConfig): string {
  // У повтора в течение дня cron называет первый запуск
  const { hour, minute, second } = config.dailyMode === "once" ? config.dailyTime : config.intervalStartTime
  let dayOfMonth = "*"
  let month = "*"
  let dayOfWeek = "*"
  
  // Месячное расписание
  if (config.monthlyEnabled) {
    if (config.monthDays.length > 0) dayOfMonth = config.monthDays.join(",")
    if (config.months.length > 0 && config.months.length < 12) {
      month = config.months.join(",")
    }
  }
  
  // Недельное расписание
  if (config.weeklyEnabled && config.weekdays.length > 0) {
    dayOfWeek = config.weekdays.join(",")
  }
  
  return `${second} ${minute} ${hour} ${dayOfMonth} ${month} ${dayOfWeek}`
}

// Парсинг CRON в конфигурацию
export function cronToConfig(cron: string): ScheduleConfig {
  const config = getDefaultScheduleConfig()
  const parts = cron.split(" ")
  
  if (parts.length !== 6) return config
  
  const [second, minute, hour, dayOfMonth, month, dayOfWeek] = parts
  
  config.dailyTime = { hour: parseInt(hour) || 0, minute: parseInt(minute) || 0, second: parseInt(second) || 0 }

  // Парсим дни месяца
  if (dayOfMonth !== "*" && dayOfMonth !== "?") {
    config.monthlyEnabled = true
    config.monthDays = dayOfMonth.split(",").map(d => parseInt(d)).filter(n => !isNaN(n))
  }
  
  // Парсим месяцы
  if (month !== "*" && month !== "?") {
    config.monthlyEnabled = true
    config.months = month.split(",").map(m => parseInt(m)).filter(n => !isNaN(n))
  }
  
  // Парсим дни недели
  if (dayOfWeek !== "*" && dayOfWeek !== "?") {
    config.weeklyEnabled = true
    config.weekdays = dayOfWeek.split(",").map(d => parseInt(d)).filter(n => !isNaN(n))
  }
  
  return config
}

// Расчёт следующих дат запуска
export function getNextRunDates(config: ScheduleConfig, count: number = 5, now: Date = new Date()): Date[] {
  const dates: Date[] = []
  let currentDay = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 0, 0, 0)
  
  // Проверяем дату начала
  if (config.startDate && config.startDate > currentDay) {
    currentDay = startOfDay(config.startDate)
  }
  
  for (let dayOffset = 0; dayOffset < 365 && dates.length < count; dayOffset++) {
    const candidate = new Date(currentDay)
    candidate.setDate(candidate.getDate() + dayOffset)
    
    // Проверяем дату окончания
    if (config.endDate && candidate > config.endDate) {
      break
    }
    
    // Проверяем повтор каждые N дней
    if (config.repeatEveryDays > 1 && config.startDate) {
      if (differenceInCalendarDays(candidate, config.startDate) % config.repeatEveryDays !== 0) continue
    }
    
    // Проверяем недельное расписание
    if (config.weeklyEnabled && config.weekdays.length > 0) {
      if (!config.weekdays.includes(candidate.getDay())) continue
    }
    
    // Проверяем месячное расписание
    if (config.monthlyEnabled) {
      if (config.monthDays.length > 0 && !config.monthDays.includes(candidate.getDate())) continue
      if (config.months.length > 0 && !config.months.includes(candidate.getMonth() + 1)) continue
    }
    
    if (config.dailyMode === "interval") {
      const until = clockSeconds(config.intervalEndTime)
      for (let at = clockSeconds(config.intervalStartTime); at <= until && dates.length < count; at += config.intervalMinutes * 60) {
        const runDate = new Date(candidate)
        runDate.setHours(0, 0, at)

        if (runDate > now) {
          dates.push(runDate)
        }
      }
    } else {
      // Single run mode
      candidate.setHours(config.dailyTime.hour, config.dailyTime.minute, config.dailyTime.second)
      
      if (candidate > now) {
        dates.push(candidate)
      }
    }
  }
  
  return dates
}
