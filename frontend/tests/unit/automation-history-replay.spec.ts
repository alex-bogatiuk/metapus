import { expect, test } from "@playwright/test"
import { getReplayBlockReason } from "../../lib/automation-helpers"
import { ids } from "../helpers"

test("only a channel delivery with a text can be sent again", () => {
  expect(getReplayBlockReason({ channelId: ids.wallet, renderedPayload: "message" })).toBeNull()
  expect(getReplayBlockReason({ channelId: null, renderedPayload: "message" })).toContain("только отправку в канал")
  expect(getReplayBlockReason({ channelId: ids.wallet, renderedPayload: null })).toContain("нет текста")
})
