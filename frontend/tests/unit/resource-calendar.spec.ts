import { expect, test } from "@playwright/test"
import {
  DEFAULT_CALENDAR_VIEW_SETTINGS,
  applyChangeToEvents,
  applyKeyboardEditKey,
  buildCalendarTimeline,
  computeMoveProposal,
  computeResizeProposal,
  formatIntervalSummary,
  packLaneEvents,
  parseCalendarViewSettings,
  projectIntervalToSpans,
  type CalendarEvent,
  type CalendarResource,
} from "@/lib/resource-calendar"

const baseResources: CalendarResource[] = [
  {
    id: "res-1",
    name: "Мастер Иванов",
    capacity: 1,
    workingWindows: [
      { startsAt: "2026-06-01T06:00:00Z", endsAt: "2026-06-01T10:00:00Z" }, // 09:00–13:00 MSK
      { startsAt: "2026-06-01T11:00:00Z", endsAt: "2026-06-01T15:00:00Z" }, // 14:00–18:00 MSK
    ],
  },
  {
    id: "res-2",
    name: "Подъёмник №1",
    capacity: 2,
    workingWindows: [
      { startsAt: "2026-06-01T06:00:00Z", endsAt: "2026-06-01T15:00:00Z" },
    ],
  },
]

const baseEvents: CalendarEvent[] = [
  {
    id: "ev-1",
    resourceId: "res-1",
    startsAt: "2026-06-01T06:00:00Z", // 09:00 MSK
    endsAt: "2026-06-01T07:00:00Z", // 10:00 MSK
    title: "БР-001 · ТО-1",
    editable: true,
  },
  {
    id: "ev-2",
    resourceId: "res-1",
    startsAt: "2026-06-01T08:00:00Z", // 11:00 MSK
    endsAt: "2026-06-01T08:30:00Z", // 11:30 MSK
    title: "БР-002 · Диагностика",
    editable: true,
  },
]

test("timeline scales and working vs full hours never clip events", () => {
  const t30 = buildCalendarTimeline({
    from: "2026-05-31T21:00:00Z",
    to: "2026-06-01T21:00:00Z",
    timeZone: "Europe/Moscow",
    scaleMinutes: 30,
    hoursMode: "working",
    resources: baseResources,
    events: baseEvents,
  })
  // Working windows 09:00–18:00 MSK with ±1h padding -> 08:00–19:00 (11 hours = 22 thirty-minute slots).
  expect(t30.startHour).toBe(8)
  expect(t30.endHour).toBe(19)
  expect(t30.slots).toHaveLength(22)
  expect(t30.slots[0].label).toBe("08:00")
  expect(t30.slots[t30.slots.length - 1].label).toBe("18:30")

  const t15 = buildCalendarTimeline({
    from: "2026-05-31T21:00:00Z",
    to: "2026-06-01T21:00:00Z",
    timeZone: "Europe/Moscow",
    scaleMinutes: 15,
    hoursMode: "working",
    resources: baseResources,
    events: baseEvents,
  })
  expect(t15.slots).toHaveLength(44)

  const tFull60 = buildCalendarTimeline({
    from: "2026-05-31T21:00:00Z",
    to: "2026-06-01T21:00:00Z",
    timeZone: "Europe/Moscow",
    scaleMinutes: 60,
    hoursMode: "full",
    resources: baseResources,
    events: baseEvents,
  })
  expect(tFull60.startHour).toBe(0)
  expect(tFull60.endHour).toBe(24)
  expect(tFull60.slots).toHaveLength(24)
})

test("timeline handles DST spring-forward day without phantom hours", () => {
  // 2026-03-29 in Europe/Berlin springs forward at 02:00 -> 03:00 (23-hour day).
  const tl = buildCalendarTimeline({
    from: "2026-03-28T23:00:00Z",
    to: "2026-03-29T22:00:00Z",
    timeZone: "Europe/Berlin",
    scaleMinutes: 60,
    hoursMode: "full",
    resources: [],
    events: [],
  })
  expect(tl.slots).toHaveLength(23)
  expect(tl.slots.map(s => s.label)).not.toContain("02:00")
  expect(tl.slots.map(s => s.label)).toContain("01:00")
  expect(tl.slots.map(s => s.label)).toContain("03:00")
})

test("overnight event automatically expands working hours to full 24h", () => {
  const overnight: CalendarEvent[] = [
    {
      id: "night-1",
      resourceId: "res-1",
      startsAt: "2026-06-01T19:00:00Z", // 22:00 MSK
      endsAt: "2026-06-01T23:00:00Z", // 02:00 next day MSK
      title: "Ночная смена",
    },
  ]
  const tl = buildCalendarTimeline({
    from: "2026-05-31T21:00:00Z",
    to: "2026-06-02T21:00:00Z",
    timeZone: "Europe/Moscow",
    scaleMinutes: 60,
    hoursMode: "working",
    resources: baseResources,
    events: overnight,
  })
  expect(tl.startHour).toBe(0)
  expect(tl.endHour).toBe(24)
})

test("event spans stay strictly proportional to duration across scales", () => {
  const tl = buildCalendarTimeline({
    from: "2026-05-31T21:00:00Z",
    to: "2026-06-01T21:00:00Z",
    timeZone: "Europe/Moscow",
    scaleMinutes: 30,
    hoursMode: "working",
    resources: baseResources,
    events: baseEvents,
  })
  const hourSpan = projectIntervalToSpans(Date.parse(baseEvents[0].startsAt), Date.parse(baseEvents[0].endsAt), tl)
  const halfHourSpan = projectIntervalToSpans(Date.parse(baseEvents[1].startsAt), Date.parse(baseEvents[1].endsAt), tl)
  expect(hourSpan).toHaveLength(1)
  expect(halfHourSpan).toHaveLength(1)
  expect(hourSpan[0].sizePercent).toBeCloseTo(halfHourSpan[0].sizePercent * 2, 5)
})

test("packLaneEvents separates overlapping events into distinct sub-lanes", () => {
  const overlapping: CalendarEvent[] = [
    { id: "a", resourceId: "res-2", startsAt: "2026-06-01T06:00:00Z", endsAt: "2026-06-01T08:00:00Z", title: "A" },
    { id: "b", resourceId: "res-2", startsAt: "2026-06-01T07:00:00Z", endsAt: "2026-06-01T09:00:00Z", title: "B" },
    { id: "c", resourceId: "res-2", startsAt: "2026-06-01T08:00:00Z", endsAt: "2026-06-01T10:00:00Z", title: "C" },
  ]
  const packed = packLaneEvents(overlapping)
  expect(packed.laneCount).toBe(2)
  const byId = new Map(packed.items.map(i => [i.event.id, i]))
  expect(byId.get("a")?.subLane).toBe(0)
  expect(byId.get("b")?.subLane).toBe(1)
  // C starts right when A ends -> reuses sub-lane 0.
  expect(byId.get("c")?.subLane).toBe(0)
})

test("move and resize proposals preserve invariants and rollback restores original events", () => {
  const tl = buildCalendarTimeline({
    from: "2026-05-31T21:00:00Z",
    to: "2026-06-01T21:00:00Z",
    timeZone: "Europe/Moscow",
    scaleMinutes: 30,
    hoursMode: "working",
    resources: baseResources,
    events: baseEvents,
  })

  const moved = computeMoveProposal(baseEvents[0], ["res-1", "res-2"], tl, {
    stepDelta: 2,
    resourceDelta: 1,
  })
  expect(moved).not.toBeNull()
  expect(moved?.toResourceId).toBe("res-2")
  expect(moved?.startsAt).toBe("2026-06-01T07:00:00.000Z")
  expect(moved?.endsAt).toBe("2026-06-01T08:00:00.000Z")

  const optimistic = applyChangeToEvents(baseEvents, moved)
  expect(optimistic[0].resourceId).toBe("res-2")
  expect(optimistic[0].startsAt).toBe("2026-06-01T07:00:00.000Z")
  // Original source array was not mutated.
  expect(baseEvents[0].resourceId).toBe("res-1")
  expect(baseEvents[0].startsAt).toBe("2026-06-01T06:00:00Z")

  // Rollback (change = null) restores exact server state.
  const rolledBack = applyChangeToEvents(baseEvents, null)
  expect(rolledBack).toEqual(baseEvents)

  // Resize end cannot collapse below 1 step (30 min).
  const shrunk = computeResizeProposal(baseEvents[0], tl, "end", -5)
  expect(shrunk).not.toBeNull()
  expect(shrunk?.startsAt).toBe("2026-06-01T06:00:00.000Z")
  expect(shrunk?.endsAt).toBe("2026-06-01T06:30:00.000Z")

  // Resize start shifts start edge without moving end edge.
  const movedStart = computeResizeProposal(baseEvents[0], tl, "start", -1)
  expect(movedStart).not.toBeNull()
  expect(movedStart?.startsAt).toBe("2026-06-01T05:30:00.000Z")
  expect(movedStart?.endsAt).toBe("2026-06-01T07:00:00.000Z")
})

test("keyboard edit maps arrows to visual axes in both horizontal and vertical orientations", () => {
  const tl = buildCalendarTimeline({
    from: "2026-05-31T21:00:00Z",
    to: "2026-06-01T21:00:00Z",
    timeZone: "Europe/Moscow",
    scaleMinutes: 30,
    hoursMode: "working",
    resources: baseResources,
    events: baseEvents,
  })

  // Horizontal: ArrowRight shifts time +30m, ArrowDown switches resource, Shift+ArrowRight extends end.
  const h1 = applyKeyboardEditKey({
    key: "ArrowRight",
    shiftKey: false,
    altKey: false,
    orientation: "horizontal",
    baseEvent: baseEvents[0],
    currentProposal: null,
    resourceIds: ["res-1", "res-2"],
    timeline: tl,
  })
  expect(h1.handled).toBe(true)
  expect(h1.proposal?.startsAt).toBe("2026-06-01T06:30:00.000Z")
  expect(h1.proposal?.toResourceId).toBe("res-1")

  const h2 = applyKeyboardEditKey({
    key: "ArrowDown",
    shiftKey: false,
    altKey: false,
    orientation: "horizontal",
    baseEvent: baseEvents[0],
    currentProposal: h1.proposal,
    resourceIds: ["res-1", "res-2"],
    timeline: tl,
  })
  expect(h2.proposal?.toResourceId).toBe("res-2")
  expect(h2.proposal?.fromResourceId).toBe("res-1")

  const h3 = applyKeyboardEditKey({
    key: "ArrowRight",
    shiftKey: true,
    altKey: false,
    orientation: "horizontal",
    baseEvent: baseEvents[0],
    currentProposal: h2.proposal,
    resourceIds: ["res-1", "res-2"],
    timeline: tl,
  })
  expect(h3.proposal?.endsAt).toBe("2026-06-01T08:00:00.000Z")
  expect(h3.proposal?.previousEndsAt).toBe(baseEvents[0].endsAt)

  // Vertical: ArrowDown shifts time +30m, ArrowRight switches resource.
  const v1 = applyKeyboardEditKey({
    key: "ArrowDown",
    shiftKey: false,
    altKey: false,
    orientation: "vertical",
    baseEvent: baseEvents[0],
    currentProposal: null,
    resourceIds: ["res-1", "res-2"],
    timeline: tl,
  })
  expect(v1.proposal?.startsAt).toBe("2026-06-01T06:30:00.000Z")

  const v2 = applyKeyboardEditKey({
    key: "ArrowRight",
    shiftKey: false,
    altKey: false,
    orientation: "vertical",
    baseEvent: baseEvents[0],
    currentProposal: v1.proposal,
    resourceIds: ["res-1", "res-2"],
    timeline: tl,
  })
  expect(v2.proposal?.toResourceId).toBe("res-2")

  // Moving back to original coordinates clears the proposal.
  const back = applyKeyboardEditKey({
    key: "ArrowLeft",
    shiftKey: false,
    altKey: false,
    orientation: "horizontal",
    baseEvent: baseEvents[0],
    currentProposal: h1.proposal,
    resourceIds: ["res-1", "res-2"],
    timeline: tl,
  })
  expect(back.handled).toBe(true)
  expect(back.proposal).toBeNull()
})

test("parseCalendarViewSettings sanitizes invalid or corrupt inputs without throwing", () => {
  expect(parseCalendarViewSettings(null)).toEqual(DEFAULT_CALENDAR_VIEW_SETTINGS)
  expect(parseCalendarViewSettings("{bad json")).toEqual(DEFAULT_CALENDAR_VIEW_SETTINGS)
  expect(
    parseCalendarViewSettings(
      JSON.stringify({
        scaleMinutes: 15,
        orientation: "vertical",
        density: "compact",
        hoursMode: "full",
        showLegend: false,
        groupByGroup: true,
      }),
    ),
  ).toEqual({
    scaleMinutes: 15,
    orientation: "vertical",
    density: "compact",
    hoursMode: "full",
    showLegend: false,
    groupByGroup: true,
  })
  expect(
    parseCalendarViewSettings(JSON.stringify({ scaleMinutes: 45, orientation: "diagonal" })),
  ).toEqual(DEFAULT_CALENDAR_VIEW_SETTINGS)
})

test("formatIntervalSummary formats same-day and cross-day intervals in target timezone", () => {
  expect(formatIntervalSummary("2026-06-01T06:00:00Z", "2026-06-01T07:30:00Z", "Europe/Moscow")).toBe(
    "01.06 09:00–10:30",
  )
  expect(formatIntervalSummary("2026-06-01T20:00:00Z", "2026-06-01T23:00:00Z", "Europe/Moscow")).toBe(
    "01.06 23:00–02.06 02:00",
  )
})
