Gates красные только в `e2e`: `frontend/tests/automation-webhook.spec.ts`, строка с `page.keyboard.press("ControlOrMeta+a")`. Лог: `.agents/consensus/tasks/041-incoming-webhook/gates-r1.log`.

Причина найдена опытом: устройство `Desktop Chrome` в Playwright даёт user agent Windows, поэтому Monaco ждёт `Ctrl+A`, а `ControlOrMeta` на macOS нажимает `Meta`. Старое условие не выделяется, и новый текст дописывается к нему. С `Control+a` все три сценария прошли.

Замени на `Control+a`. Больше ничего не меняй. Браузер запускать не нужно: это сделают gates.
