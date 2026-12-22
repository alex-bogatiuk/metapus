import { useEffect } from "react"
import { useWebsocket } from "@/hooks/useWebsocket"
import { useNotificationStore } from "@/stores/useNotificationStore"

/**
 * Keeps the notification store current: messages of the shared WebSocket as
 * they arrive and a slow poll behind it. Mounted once, in the notification
 * panel, which is always in the shell; what shows the count only reads the store.
 */
export function useNotificationFeed() {
    const { lastMessage } = useWebsocket()
    const handleWsMessage = useNotificationStore((s) => s.handleWsMessage)
    const startPolling = useNotificationStore((s) => s.startPolling)
    const stopPolling = useNotificationStore((s) => s.stopPolling)

    useEffect(() => {
        startPolling()
        return () => stopPolling()
    }, [startPolling, stopPolling])

    useEffect(() => {
        if (lastMessage?.type === "notification") handleWsMessage(lastMessage)
    }, [lastMessage, handleWsMessage])
}
